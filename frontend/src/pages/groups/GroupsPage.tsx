import React, { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Save, Trash2, Layers, Search, X, GripVertical } from 'lucide-react'
import { api } from '@/api/client'
import type { GroupMatchRules, NodeGroup, ProxyNode, RegionInfo, Subscription } from '@/types'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input, SelectNative } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useToast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useReorderableList } from '@/lib/useReorderableList'
import { PROTOCOLS } from '@/lib/constants'

const STRATEGY_LABELS: Record<'url-test' | 'fallback' | 'load-balance', string> = {
  'url-test': '自动测速 (url-test)',
  fallback: '故障转移 (fallback)',
  'load-balance': '负载均衡 (load-balance)',
}

const EMPTY_MATCH_RULES: GroupMatchRules = {
  match_all: false,
  regions: [],
  subscription_ids: [],
  include_manual: null,
  include_regex: '',
  exclude_regex: '',
  protocols: [],
}

interface DraftGroup {
  id?: number
  name: string
  strategy: 'url-test' | 'fallback' | 'load-balance'
  included_node_ids: number[]
  test_url: string
  test_interval: number
  tolerance: number
  lb_strategy: string
  sort_order: number
}

const emptyDraft = (): DraftGroup => ({
  name: '',
  strategy: 'url-test',
  included_node_ids: [],
  test_url: 'https://www.gstatic.com/generate_204',
  test_interval: 300,
  tolerance: 50,
  lb_strategy: 'consistent-hashing',
  sort_order: 0,
})

const normalizeStrategy = (s: string): 'url-test' | 'fallback' | 'load-balance' => {
  if (s === 'fallback' || s === 'load-balance') return s
  return 'url-test'
}

const hasLegacyDynamicRules = (g: NodeGroup): boolean => {
  const r = g.match_rules
  if (!r) return (g.excluded_node_ids?.length || 0) > 0
  return (
    !!r.match_all ||
    (r.regions?.length || 0) > 0 ||
    (r.subscription_ids?.length || 0) > 0 ||
    r.include_manual !== null && r.include_manual !== undefined ||
    !!r.include_regex?.trim() ||
    !!r.exclude_regex?.trim() ||
    (r.protocols?.length || 0) > 0 ||
    (g.excluded_node_ids?.length || 0) > 0
  )
}

export function GroupsPage() {
  const { toast } = useToast()
  const qc = useQueryClient()

  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: () => api.get<{ items: NodeGroup[] }>('/api/groups'),
  })
  const groups = groupsData?.items || []

  const { data: nodesData } = useQuery({
    queryKey: ['nodes-all-for-groups'],
    queryFn: () => api.get<{ items: ProxyNode[] }>('/api/nodes?enabled=true'),
  })
  const allNodes = nodesData?.items || []

  const { data: subsData } = useQuery({
    queryKey: ['subscriptions'],
    queryFn: () => api.get<{ items: Subscription[] }>('/api/subscriptions'),
  })
  const subscriptions = subsData?.items || []

  const { data: regionsData } = useQuery({
    queryKey: ['regions'],
    queryFn: () => api.get<{ regions: RegionInfo[] }>('/api/regions'),
    staleTime: 60 * 60 * 1000,
  })
  const regions = regionsData?.regions || []

  const regionMap = useMemo(() => {
    const m: Record<string, RegionInfo> = {}
    regions.forEach((r) => (m[r.code] = r))
    return m
  }, [regions])

  const subMap = useMemo(() => {
    const m: Record<number, string> = {}
    subscriptions.forEach((s) => (m[s.id] = s.name))
    return m
  }, [subscriptions])

  const nodeMap = useMemo(() => {
    const m = new Map<number, ProxyNode>()
    allNodes.forEach((n) => m.set(n.id, n))
    return m
  }, [allNodes])

  const [selectedId, setSelectedId] = useState<number | 'new' | null>(null)
  const [draft, setDraft] = useState<DraftGroup>(emptyDraft())

  // Add-node modal state
  const [addModalOpen, setAddModalOpen] = useState(false)
  const [modalSearch, setModalSearch] = useState('')
  const [modalRegion, setModalRegion] = useState('ALL')
  const [modalProto, setModalProto] = useState('ALL')
  const [modalSource, setModalSource] = useState('ALL')
  const [modalCheckedIds, setModalCheckedIds] = useState<number[]>([])

  // Keep selectedId valid when a selected group is deleted; do not auto-select on initial entry
  useEffect(() => {
    if (selectedId === null || selectedId === 'new') return
    if (!groups.some((g) => g.id === selectedId)) {
      setSelectedId(null)
    }
  }, [groups, selectedId])

  const selectGroup = (g: NodeGroup) => {
    setSelectedId(g.id)
    setDraft({
      id: g.id,
      name: g.name,
      strategy: normalizeStrategy(g.strategy),
      included_node_ids: Array.from(new Set(g.included_node_ids || [])),
      test_url: g.test_url || 'https://www.gstatic.com/generate_204',
      test_interval: g.test_interval || 300,
      tolerance: g.tolerance || 50,
      lb_strategy: g.lb_strategy || 'consistent-hashing',
      sort_order: g.sort_order || 0,
    })

    // Smoothly migrate legacy groups that still have dynamic match rules into explicit node list
    if (hasLegacyDynamicRules(g)) {
      api
        .post<{ count: number; nodes: ProxyNode[] }>('/api/groups/preview-match', {
          match_rules: g.match_rules || EMPTY_MATCH_RULES,
          included_node_ids: g.included_node_ids || [],
          excluded_node_ids: g.excluded_node_ids || [],
        })
        .then((res) => {
          const ids = Array.from(new Set((res.nodes || []).map((n) => n.id)))
          setDraft((prev) => (prev.id === g.id ? { ...prev, included_node_ids: ids } : prev))
        })
        .catch(() => {})
    }
  }

  const saveMutation = useMutation({
    mutationFn: async (d: DraftGroup) => {
      const payload = {
        name: d.name,
        strategy: d.strategy,
        region_hint: '',
        match_rules: EMPTY_MATCH_RULES,
        nested_group_ids: [],
        included_node_ids: Array.from(new Set(d.included_node_ids)),
        excluded_node_ids: [],
        test_url: d.test_url,
        test_interval: d.test_interval,
        tolerance: d.tolerance,
        lb_strategy: d.lb_strategy,
        sort_order: d.sort_order,
      }
      if (d.id) {
        return api.put<{ item: NodeGroup }>(`/api/groups/${d.id}`, payload)
      }
      return api.post<{ item: NodeGroup }>('/api/groups', payload)
    },
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['groups'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      selectGroup(res.item)
      toast('分组已保存', { type: 'success' })
    },
    onError: (e: any) => toast('保存失败', { type: 'error', description: e.message }),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.del(`/api/groups/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['groups'] })
      setSelectedId(null)
      toast('分组已删除', { type: 'success' })
    },
    onError: (e: any) => toast('删除失败', { type: 'error', description: e.message }),
  })

  const reorderGroupsMutation = useMutation({
    mutationFn: (ids: number[]) => api.put('/api/groups/reorder', { ids }),
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['groups'] })
      toast('排序保存失败', { type: 'error', description: e.message })
    },
  })

  const groupDrag = useReorderableList({
    items: groups,
    onReorder: (orderedIds, nextItems) => {
      qc.setQueryData(['groups'], (old: { items: NodeGroup[] } | undefined) =>
        old ? { ...old, items: nextItems } : { items: nextItems },
      )
      reorderGroupsMutation.mutate(orderedIds)
    },
  })

  const groupNodes = useMemo(() => {
    const list: ProxyNode[] = []
    for (const id of draft.included_node_ids) {
      const n = nodeMap.get(id)
      if (n) list.push(n)
    }
    return list
  }, [draft.included_node_ids, nodeMap])

  const modalFilteredNodes = useMemo(() => {
    const q = modalSearch.trim().toLowerCase()
    return allNodes.filter((n) => {
      if (q) {
        const displayName = (n.display_name || n.name).toLowerCase()
        const endpoint = `${n.server}:${n.port}`.toLowerCase()
        if (!displayName.includes(q) && !n.name.toLowerCase().includes(q) && !endpoint.includes(q)) return false
      }
      if (modalRegion !== 'ALL' && (n.effective_region || 'OTHER') !== modalRegion) {
        return false
      }
      if (modalProto !== 'ALL' && n.protocol.toLowerCase() !== modalProto) {
        return false
      }
      if (modalSource === 'manual' && n.subscription_id) {
        return false
      }
      if (modalSource !== 'ALL' && modalSource !== 'manual') {
        if (String(n.subscription_id || '') !== modalSource) return false
      }
      return true
    })
  }, [allNodes, modalSearch, modalRegion, modalProto, modalSource])

  const allModalFilteredChecked =
    modalFilteredNodes.length > 0 && modalFilteredNodes.every((n) => modalCheckedIds.includes(n.id))

  const toggleModalSelectAll = () => {
    const filteredIds = modalFilteredNodes.map((n) => n.id)
    if (allModalFilteredChecked) {
      const drop = new Set(filteredIds)
      setModalCheckedIds((prev) => prev.filter((id) => !drop.has(id)))
    } else {
      setModalCheckedIds((prev) => Array.from(new Set([...prev, ...filteredIds])))
    }
  }

  const toggleModalOne = (id: number) => {
    setModalCheckedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const openAddNodesModal = () => {
    setModalSearch('')
    setModalRegion('ALL')
    setModalProto('ALL')
    setModalSource('ALL')
    setModalCheckedIds(Array.from(new Set(draft.included_node_ids)))
    setAddModalOpen(true)
  }

  const confirmAddNodes = () => {
    setDraft((prev) => ({
      ...prev,
      included_node_ids: Array.from(new Set(modalCheckedIds)),
    }))
    setAddModalOpen(false)
  }

  return (
    <div data-ui="分组页" className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
      {/* Left Sidebar: Full-height Group List */}
      <Card data-ui="分组页/列表" className="lg:col-span-4 xl:col-span-3 lg:h-[calc(100vh-6.75rem)] lg:sticky lg:top-20 flex flex-col">
        <CardHeader className="px-3.5 py-3 border-b border-border shrink-0">
          <div className="flex items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold">
              <Layers className="h-4 w-4 text-blue-600 dark:text-blue-400" />
              列表
            </CardTitle>
            <Button
              size="sm"
              onClick={() => {
                setSelectedId('new')
                setDraft(emptyDraft())
              }}
            >
              <Plus className="h-3.5 w-3.5" />
              添加
            </Button>
          </div>
        </CardHeader>
        <CardContent className="p-2 flex-1 overflow-y-auto space-y-1">
          {groups.length === 0 ? (
            <div className="py-10 text-center text-xs text-muted-foreground">暂无数据</div>
          ) : (
            groups.map((g) => (
              <div
                key={g.id}
                role="button"
                tabIndex={0}
                {...groupDrag.getRowProps(g.id)}
                onClick={() => selectGroup(g)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    selectGroup(g)
                  }
                }}
                className={cn(
                  'w-full text-left rounded-lg px-2.5 py-2 transition-colors border cursor-pointer',
                  selectedId === g.id
                    ? 'bg-blue-600/10 border-blue-500/40 dark:bg-blue-500/15'
                    : 'border-transparent hover:bg-muted/60',
                  groupDrag.draggingId === g.id && 'opacity-50',
                  groupDrag.dragOverId === g.id && groupDrag.draggingId !== null && groupDrag.draggingId !== g.id && 'ring-2 ring-blue-500/50',
                )}
              >
                <div className="flex items-center justify-between gap-1.5">
                  <button
                    type="button"
                    title="拖拽排序"
                    aria-label={`拖拽排序 ${g.name}`}
                    {...groupDrag.getHandleProps(g.id)}
                    className="p-0.5 rounded text-muted-foreground/70 hover:text-foreground hover:bg-muted cursor-grab active:cursor-grabbing shrink-0"
                  >
                    <GripVertical className="h-3.5 w-3.5" />
                  </button>
                  <span className="font-medium text-sm truncate flex-1 min-w-0">{g.name}</span>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <Badge variant="emerald" className="font-mono tabular-nums">
                      {g.matched_node_count}
                    </Badge>
                    <button
                      type="button"
                      title="删除"
                      aria-label={`删除 ${g.name}`}
                      onClick={(e) => {
                        e.stopPropagation()
                        if (window.confirm(`确认删除「${g.name}」？`)) {
                          deleteMutation.mutate(g.id)
                        }
                      }}
                      className="p-1 rounded text-muted-foreground hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
                <div className="flex items-center gap-2 mt-0.5 text-[11px] text-muted-foreground">
                  <span className="font-mono">{g.strategy}</span>
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      {/* Right Workbench: Editor + Node List */}
      <div className="lg:col-span-8 xl:col-span-9 space-y-4">
        {selectedId === null ? null : (
          <>
            <Card data-ui="分组页/编辑属性">
              <CardHeader className="flex flex-row items-center justify-between gap-3 px-4 py-3 border-b border-border">
                <div>
                  <CardTitle className="text-base">{draft.id ? '编辑' : '添加'}</CardTitle>
                </div>
                <div className="flex items-center gap-2">
                  <Button size="sm" disabled={saveMutation.isPending || !draft.name.trim()} onClick={() => saveMutation.mutate(draft)}>
                    <Save className="h-3.5 w-3.5" />
                    {saveMutation.isPending ? '保存中...' : '保存'}
                  </Button>
                </div>
              </CardHeader>

              <CardContent className="p-4 space-y-3">
                {/* Basic Config: Left-aligned labels tightly adjacent to inputs */}
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  <div className="flex items-center gap-2">
                    <label className="text-left text-xs font-medium text-muted-foreground shrink-0 whitespace-nowrap">名称</label>
                    <Input
                      className="h-8 text-xs flex-1 min-w-0"
                      value={draft.name}
                      onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                      placeholder="如 🇭🇰 香港-自动"
                    />
                  </div>
                  <div className="flex items-center gap-2">
                    <label className="text-left text-xs font-medium text-muted-foreground shrink-0 whitespace-nowrap">策略</label>
                    <SelectNative
                      className="h-8 text-xs flex-1 min-w-0"
                      value={draft.strategy}
                      onChange={(e) => setDraft({ ...draft, strategy: e.target.value as DraftGroup['strategy'] })}
                    >
                      {Object.entries(STRATEGY_LABELS).map(([k, v]) => (
                        <option key={k} value={k}>
                          {v}
                        </option>
                      ))}
                    </SelectNative>
                  </div>
                </div>

                {/* Strategy Parameters: Left-aligned labels tightly adjacent to inputs & roomy LB select */}
                <div className="flex flex-col md:flex-row md:items-center gap-3 pt-3 border-t border-border/60">
                  <div className="flex-1 min-w-[200px] flex items-center gap-2">
                    <label className="text-left text-xs text-muted-foreground shrink-0 whitespace-nowrap">延迟 URL</label>
                    <Input
                      className="h-8 font-mono text-xs flex-1 min-w-0"
                      value={draft.test_url}
                      onChange={(e) => setDraft({ ...draft, test_url: e.target.value })}
                    />
                  </div>
                  <div className="w-full md:w-[148px] shrink-0 flex items-center gap-2">
                    <label className="text-left text-xs text-muted-foreground shrink-0 whitespace-nowrap">周期(秒)</label>
                    <Input
                      type="number"
                      className="h-8 font-mono text-xs tabular-nums flex-1 min-w-0"
                      value={draft.test_interval}
                      onChange={(e) => setDraft({ ...draft, test_interval: Number(e.target.value) })}
                    />
                  </div>
                  {draft.strategy === 'load-balance' ? (
                    <div className="w-full md:w-[248px] shrink-0 flex items-center gap-2">
                      <label className="text-left text-xs text-muted-foreground shrink-0 whitespace-nowrap">LB 策略</label>
                      <SelectNative
                        className="h-8 text-xs flex-1 min-w-0"
                        value={draft.lb_strategy}
                        onChange={(e) => setDraft({ ...draft, lb_strategy: e.target.value })}
                      >
                        <option value="consistent-hashing">consistent-hashing</option>
                        <option value="round-robin">round-robin</option>
                      </SelectNative>
                    </div>
                  ) : (
                    <div className="w-full md:w-[148px] shrink-0 flex items-center gap-2">
                      <label className="text-left text-xs text-muted-foreground shrink-0 whitespace-nowrap">容差(ms)</label>
                      <Input
                        type="number"
                        className="h-8 font-mono text-xs tabular-nums flex-1 min-w-0"
                        value={draft.tolerance}
                        onChange={(e) => setDraft({ ...draft, tolerance: Number(e.target.value) })}
                      />
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>

            {/* Group Node List */}
            <Card data-ui="分组页/节点列表">
              <CardHeader className="py-3 px-4 border-b border-border flex flex-row items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <CardTitle className="text-sm">节点列表</CardTitle>
                  <Badge variant="emerald" className="font-mono tabular-nums">
                    {groupNodes.length} 个节点
                  </Badge>
                </div>
                <div className="flex items-center gap-2">
                  {groupNodes.length > 0 && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setDraft((prev) => ({ ...prev, included_node_ids: [] }))}
                    >
                      清空
                    </Button>
                  )}
                  <Button size="sm" variant="outline" onClick={openAddNodesModal}>
                    <Plus className="h-3.5 w-3.5" />
                    添加节点
                  </Button>
                </div>
              </CardHeader>
              <CardContent className="p-4">
                {groupNodes.length === 0 ? (
                  <p className="text-xs text-muted-foreground py-4 text-center">
                    暂无节点，请点击右上角「添加节点」筛选并录入节点。
                  </p>
                ) : (
                  <div className="divide-y divide-border/60 rounded-lg border border-border max-h-[420px] overflow-y-auto">
                    {groupNodes.map((n) => (
                      <div key={n.id} className="flex items-center justify-between gap-3 px-3 py-2 text-xs hover:bg-muted/40">
                        <div className="flex items-center gap-2 min-w-0">
                          <span className="shrink-0">{regionMap[n.effective_region]?.flag || '🌐'}</span>
                          <span className="font-medium text-foreground truncate" title={n.display_name || n.name}>
                            {n.display_name || n.name}
                          </span>
                          <span className="font-mono text-[10px] text-muted-foreground uppercase shrink-0">
                            {n.protocol === 'hysteria2' ? 'HY2' : n.protocol}
                          </span>
                          <span className="hidden sm:inline font-mono tabular-nums text-[11px] text-muted-foreground shrink-0">
                            {n.server}:{n.port}
                          </span>
                          {n.last_latency_ms !== null &&
                            n.last_latency_ms !== undefined &&
                            n.last_latency_ms >= 0 && (
                              <span className="font-mono tabular-nums text-[11px] text-emerald-600 dark:text-emerald-400 shrink-0">
                                {n.last_latency_ms}ms
                              </span>
                            )}
                        </div>
                        <button
                          type="button"
                          title="移出节点列表"
                          onClick={() =>
                            setDraft((prev) => ({
                              ...prev,
                              included_node_ids: prev.included_node_ids.filter((id) => id !== n.id),
                            }))
                          }
                          className="p-1 rounded text-muted-foreground hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 shrink-0"
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </CardContent>
            </Card>
          </>
        )}
      </div>

      {/* Add Nodes Filter & Multi-select Dialog */}
      <Dialog open={addModalOpen} onOpenChange={setAddModalOpen}>
        <DialogContent data-ui="分组页/添加节点弹窗" className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>添加节点到分组</DialogTitle>
            <DialogDescription>通过条件筛选并勾选节点，点击「确定」后将同步更新当前节点列表。</DialogDescription>
          </DialogHeader>

          {/* Modal Filter Bar */}
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[180px]">
              <Search className="h-3.5 w-3.5 text-muted-foreground absolute left-2.5 top-2.5" />
              <Input
                placeholder="搜索节点名称或地址..."
                className="pl-8 h-8 text-xs"
                value={modalSearch}
                onChange={(e) => setModalSearch(e.target.value)}
              />
            </div>
            <SelectNative className="w-32 h-8 text-xs" value={modalRegion} onChange={(e) => setModalRegion(e.target.value)}>
              <option value="ALL">全部地区</option>
              {regions.map((r) => (
                <option key={r.code} value={r.code}>
                  {r.flag} {r.name_zh} ({r.code})
                </option>
              ))}
            </SelectNative>
            <SelectNative className="w-28 h-8 text-xs" value={modalProto} onChange={(e) => setModalProto(e.target.value)}>
              <option value="ALL">全部协议</option>
              {PROTOCOLS.map((p) => (
                <option key={p} value={p}>
                  {p === 'hysteria2' ? 'HY2' : p.toUpperCase()}
                </option>
              ))}
            </SelectNative>
            <SelectNative className="w-36 h-8 text-xs" value={modalSource} onChange={(e) => setModalSource(e.target.value)}>
              <option value="ALL">全部来源</option>
              <option value="manual">自建</option>
              {subscriptions.map((s) => (
                <option key={s.id} value={String(s.id)}>
                  {s.name}
                </option>
              ))}
            </SelectNative>
          </div>

          {/* Modal Selectable Table */}
          <div className="rounded-lg border border-border overflow-hidden">
            <div className="flex items-center justify-between gap-3 px-3 py-2 border-b border-border bg-muted/40 text-xs font-medium text-muted-foreground">
              <label className="inline-flex items-center gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  className="rounded border-input accent-blue-600"
                  checked={allModalFilteredChecked}
                  onChange={toggleModalSelectAll}
                />
                <span>节点</span>
              </label>
              <span>来源</span>
            </div>

            <div className="max-h-80 overflow-y-auto divide-y divide-border/50">
              {modalFilteredNodes.length === 0 ? (
                <div className="py-8 text-center text-xs text-muted-foreground">当前筛选条件下暂无可用节点</div>
              ) : (
                modalFilteredNodes.map((n) => {
                  const checked = modalCheckedIds.includes(n.id)
                  const sourceLabel = n.subscription_id ? subMap[n.subscription_id] || '订阅' : '自建'
                  return (
                    <label
                      key={n.id}
                      className="flex items-center justify-between gap-3 px-3 py-2 text-xs hover:bg-muted/40 cursor-pointer"
                    >
                      <div className="flex items-center gap-2.5 min-w-0">
                        <input
                          type="checkbox"
                          className="rounded border-input accent-blue-600 shrink-0"
                          checked={checked}
                          onChange={() => toggleModalOne(n.id)}
                        />
                        <span className="shrink-0">{regionMap[n.effective_region]?.flag || '🌐'}</span>
                        <span className="font-medium text-foreground truncate" title={n.name}>
                          {n.name}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground uppercase shrink-0">
                          {n.protocol === 'hysteria2' ? 'HY2' : n.protocol}
                        </span>
                        <span className="hidden sm:inline font-mono tabular-nums text-[11px] text-muted-foreground shrink-0">
                          {n.server}:{n.port}
                        </span>
                      </div>
                      <Badge variant="slate" className="text-[10px] px-1.5 py-0 shrink-0">
                        {sourceLabel}
                      </Badge>
                    </label>
                  )
                })
              )}
            </div>
          </div>

          <div className="flex items-center justify-between gap-2 pt-1">
            <span className="text-xs font-mono tabular-nums text-muted-foreground">
              筛选 {modalFilteredNodes.length} 条 · 已勾选 {modalCheckedIds.length} 条
            </span>
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" onClick={() => setAddModalOpen(false)}>
                取消
              </Button>
              <Button size="sm" onClick={confirmAddNodes}>
                确定{modalCheckedIds.length > 0 ? ` (${modalCheckedIds.length})` : ''}
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  useReactTable,
  getCoreRowModel,
  flexRender,
  type ColumnDef,
} from '@tanstack/react-table'
import { QRCodeSVG } from 'qrcode.react'
import {
  Plus,
  RefreshCw,
  Trash2,
  Pencil,
  Zap,
  Gauge,
  Search,
  Rss,
  Loader2,
  ChevronDown,
  ChevronRight,
  HelpCircle,
  QrCode,
  Copy,
  CopyPlus,
  GripVertical,
} from 'lucide-react'
import { api, streamSSE } from '@/api/client'
import type { CanonicalNodeConfig, ProbeEvent, ProberStatus, ProxyNode, RegionInfo, Subscription } from '@/types'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input, SelectNative, Textarea } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useToast } from '@/components/ui/toast'
import { copyToClipboard, formatBytes, formatTimeAgo } from '@/lib/utils'
import { buildNodeShareUri } from '@/lib/shareUri'
import { useReorderableList } from '@/lib/useReorderableList'
import { PROTOCOLS } from '@/lib/constants'

const protocolLabel = (p: string) => (p === 'socks5' ? 'SOCKS' : p.toUpperCase())

const supportsTCPing = (protocol: string) => {
  const lp = protocol.toLowerCase()
  return lp !== 'hysteria2' && lp !== 'tuic'
}

const formatProbeTime = (iso?: string | null) => {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const PROTO_COLORS: Record<string, string> = {
  vless: 'bg-blue-100 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300',
  vmess: 'bg-indigo-100 text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300',
  trojan: 'bg-violet-100 text-violet-700 dark:bg-violet-500/20 dark:text-violet-300',
  ss: 'bg-sky-100 text-sky-700 dark:bg-sky-500/20 dark:text-sky-300',
  hysteria2: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300',
  tuic: 'bg-teal-100 text-teal-700 dark:bg-teal-500/20 dark:text-teal-300',
  socks5: 'bg-slate-200 text-slate-700 dark:bg-slate-700 dark:text-slate-200',
  http: 'bg-slate-200 text-slate-700 dark:bg-slate-700 dark:text-slate-200',
}

export function NodesPage() {
  const navigate = useNavigate()
  const { toast } = useToast()
  const qc = useQueryClient()

  // Filters
  const [search, setSearch] = useState('')
  const [filterRegion, setFilterRegion] = useState('ALL')
  const [filterProto, setFilterProto] = useState('all')
  const [filterEnabled, setFilterEnabled] = useState('all')
  const [sortBy, setSortBy] = useState('id')
  const [sortOrder, setSortOrder] = useState('ASC')
  const isReorderEnabled =
    search.trim() === '' &&
    filterRegion === 'ALL' &&
    filterProto === 'all' &&
    filterEnabled === 'all' &&
    sortBy === 'id' &&
    sortOrder === 'ASC'
  const [expandedSubs, setExpandedSubs] = useState<Record<number, boolean>>({})
  const cachedProbeStatus = qc.getQueryData<ProberStatus>(['probe-status'])
  const [probeMode, setProbeMode] = useState<'tcping' | 'proxy_http'>(() =>
    cachedProbeStatus && !cachedProbeStatus.mihomo_available ? 'tcping' : 'proxy_http',
  )
  const prevMihomoAvailableRef = useRef<boolean | undefined>(cachedProbeStatus?.mihomo_available)

  // Selection & Batch
  const [selectedIds, setSelectedIds] = useState<number[]>([])

  // Probe SSE state
  const [probing, setProbing] = useState<{ jobId: string; total: number; completed: number; mode: string } | null>(null)
  const probeAbortRef = useRef<AbortController | null>(null)

  // Node Sheet Drawer
  const [sheetOpen, setSheetOpen] = useState(false)
  const [sheetMode, setSheetMode] = useState<'form' | 'import'>('form')
  const [editingNode, setEditingNode] = useState<ProxyNode | null>(null)
  const [cloneNode, setCloneNode] = useState<ProxyNode | null>(null)
  const [qrNode, setQrNode] = useState<{ name: string; uri: string } | null>(null)

  // Subscription Dialog
  const [subDialogOpen, setSubDialogOpen] = useState(false)
  const [editingSub, setEditingSub] = useState<Subscription | null>(null)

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

  const { data: probeStatus } = useQuery({
    queryKey: ['probe-status'],
    queryFn: () => api.get<ProberStatus>('/api/nodes/probe/status'),
    staleTime: 5 * 60 * 1000,
  })

  useEffect(() => {
    if (!probeStatus) return
    if (!probeStatus.mihomo_available) {
      setProbeMode('tcping')
    } else if (prevMihomoAvailableRef.current !== true) {
      setProbeMode('proxy_http')
    }
    prevMihomoAvailableRef.current = probeStatus.mihomo_available
  }, [probeStatus])

  const { data: subsData, isLoading: subsLoading } = useQuery({
    queryKey: ['subscriptions'],
    queryFn: () => api.get<{ items: Subscription[] }>('/api/subscriptions'),
  })
  const subscriptions = subsData?.items || []

  const nodesQueryString = useMemo(() => {
    const params = new URLSearchParams()
    if (filterRegion !== 'ALL') params.set('region', filterRegion)
    if (filterProto !== 'all') params.set('protocol', filterProto)
    if (filterEnabled !== 'all') params.set('enabled', filterEnabled)
    if (search.trim()) params.set('q', search.trim())
    params.set('sort', sortBy)
    params.set('order', sortOrder)
    return params.toString()
  }, [filterRegion, filterProto, filterEnabled, search, sortBy, sortOrder])

  const { data: nodesData, isLoading: nodesLoading } = useQuery({
    queryKey: ['nodes', nodesQueryString],
    queryFn: () => api.get<{ items: ProxyNode[]; total: number }>(`/api/nodes?${nodesQueryString}`),
  })
  const nodes = nodesData?.items || []
  const manualNodes = useMemo(() => nodes.filter((n) => !n.subscription_id), [nodes])
  const subNodesMap = useMemo(() => {
    const m: Record<number, ProxyNode[]> = {}
    for (const n of nodes) {
      if (n.subscription_id) {
        if (!m[n.subscription_id]) m[n.subscription_id] = []
        m[n.subscription_id].push(n)
      }
    }
    return m
  }, [nodes])

  // Cleanup SSE stream on unmount
  useEffect(() => {
    return () => {
      probeAbortRef.current?.abort()
    }
  }, [])

  // Drop stale selected IDs when manual node list changes (filter/delete)
  useEffect(() => {
    const visible = new Set(manualNodes.map((n) => n.id))
    setSelectedIds((prev) => {
      const next = prev.filter((id) => visible.has(id))
      return next.length === prev.length ? prev : next
    })
  }, [manualNodes])

  // --- Probing via fetch SSE ---
  const triggerProbe = async (nodeIds: number[], includeSpeed: boolean) => {
    const modeToUse = includeSpeed ? 'proxy_http' : probeMode
    let targetIds = nodeIds
    if (modeToUse === 'tcping') {
      const nodeMap = new Map(nodes.map((n) => [n.id, n]))
      targetIds = nodeIds.filter((id) => {
        const node = nodeMap.get(id)
        return node ? supportsTCPing(node.protocol) : true
      })
      if (targetIds.length === 0) {
        toast('所选节点均不支持 TCP 测速，请切换至「真实延迟」模式', { type: 'info' })
        return
      }
    }

    try {
      probeAbortRef.current?.abort()
      const controller = new AbortController()
      probeAbortRef.current = controller

      const res = await api.post<{ job_id: string; mode: string; total: number }>('/api/nodes/probe', {
        node_ids: targetIds,
        include_speed: includeSpeed,
        mode: modeToUse,
      })
      setProbing({ jobId: res.job_id, total: res.total, completed: 0, mode: res.mode })

      let finished = false
      await streamSSE(`/api/nodes/probe/stream?jobId=${encodeURIComponent(res.job_id)}`, {
        signal: controller.signal,
        onEvent: (eventName, ev: ProbeEvent) => {
          if (eventName === 'start') {
            setProbing((prev) => (prev ? { ...prev, mode: ev.mode, total: ev.total } : null))
            if (ev.message) {
              toast(ev.message, { type: 'info' })
            }
            return
          }
          if (eventName === 'result') {
            setProbing((prev) => (prev ? { ...prev, completed: ev.completed } : null))
            qc.setQueriesData<{ items: ProxyNode[]; total: number }>({ queryKey: ['nodes'] }, (old) => {
              if (!old) return old
              return {
                ...old,
                items: old.items.map((n) =>
                  n.id === ev.node_id
                    ? {
                        ...n,
                        last_latency_ms: ev.latency_ms ?? n.last_latency_ms,
                        last_speed_mbps: ev.speed_mbps !== undefined ? ev.speed_mbps : n.last_speed_mbps,
                        last_probe_mode: ev.probe_mode || n.last_probe_mode,
                        last_probe_error: ev.error || '',
                        last_probed_at: ev.probed_at || n.last_probed_at,
                      }
                    : n,
                ),
              }
            })
            return
          }
          if (eventName === 'done') {
            finished = true
            probeAbortRef.current = null
            setProbing(null)
            qc.invalidateQueries({ queryKey: ['nodes'] })
            toast('节点测速完成', { type: 'success' })
          }
        },
      })

      if (!finished && !controller.signal.aborted) {
        probeAbortRef.current = null
        setProbing(null)
        qc.invalidateQueries({ queryKey: ['nodes'] })
      }
    } catch (err: any) {
      if (err?.name === 'AbortError') return
      probeAbortRef.current = null
      setProbing(null)
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast('测速失败或连接中断', { type: 'error', description: err?.message })
    }
  }

  // --- Mutations ---
  const toggleNodeMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) => api.put(`/api/nodes/${id}`, { enabled }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['nodes'] }),
    onError: (e: any) => toast('更新失败', { type: 'error', description: e.message }),
  })

  const deleteNodeMutation = useMutation({
    mutationFn: (id: number) => api.del(`/api/nodes/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast('节点已删除', { type: 'success' })
    },
    onError: (e: any) => toast('删除失败', { type: 'error', description: e.message }),
  })

  const batchMutation = useMutation({
    mutationFn: (payload: { ids: number[]; action: string; region_override?: string }) =>
      api.post('/api/nodes/batch', payload),
    onSuccess: (_, vars) => {
      setSelectedIds([])
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast(`批量操作已完成 (${vars.ids.length} 个节点)`, { type: 'success' })
    },
    onError: (e: any) => toast('批量操作失败', { type: 'error', description: e.message }),
  })

  const syncSubMutation = useMutation({
    mutationFn: (id: number) => api.post<{ summary: { added: number; updated: number; removed: number; total: number } }>(`/api/subscriptions/${id}/sync`),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['subscriptions'] })
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast('订阅同步成功', {
        type: 'success',
        description: `新增 ${res.summary.added} · 更新 ${res.summary.updated} · 移除 ${res.summary.removed}`,
      })
    },
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['subscriptions'] })
      toast('同步失败', { type: 'error', description: e.message })
    },
  })

  const syncAllMutation = useMutation({
    mutationFn: () => api.post<{ summaries: any[]; errors: string[] }>('/api/subscriptions/sync-all'),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['subscriptions'] })
      qc.invalidateQueries({ queryKey: ['nodes'] })
      if (res.errors?.length) {
        toast(`部分订阅同步失败 (${res.errors.length})`, { type: 'error', description: res.errors[0] })
      } else {
        toast('全部订阅已刷新', { type: 'success' })
      }
    },
  })

  const deleteSubMutation = useMutation({
    mutationFn: (id: number) => api.del(`/api/subscriptions/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['subscriptions'] })
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast('订阅源及关联节点已删除', { type: 'success' })
    },
    onError: (e: any) => toast('删除失败', { type: 'error', description: e.message }),
  })

  const reorderNodesMutation = useMutation({
    mutationFn: (ids: number[]) => api.put('/api/nodes/reorder', { ids }),
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['nodes'] })
      toast('排序保存失败', { type: 'error', description: e.message })
    },
  })

  const nodeDrag = useReorderableList({
    items: manualNodes,
    enabled: isReorderEnabled,
    onReorder: (orderedIds, nextManualItems) => {
      qc.setQueryData(['nodes', nodesQueryString], (old: { items: ProxyNode[] } | undefined) => {
        if (!old) return old
        const subNodes = old.items.filter((n) => !!n.subscription_id)
        return { ...old, items: [...nextManualItems, ...subNodes] }
      })
      reorderNodesMutation.mutate(orderedIds)
    },
  })

  const toggleSelectAll = () => {
    if (selectedIds.length === manualNodes.length && manualNodes.length > 0) {
      setSelectedIds([])
    } else {
      setSelectedIds(manualNodes.map((n) => n.id))
    }
  }

  const toggleSelectOne = (id: number) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const handleCopyNode = async (n: ProxyNode) => {
    const uri = buildNodeShareUri(n)
    await copyToClipboard(uri)
    toast('已复制节点链接', { type: 'success', description: n.name })
  }

  const handleCloneNode = (n: ProxyNode) => {
    setEditingNode(null)
    setCloneNode(n)
    setSheetMode('form')
    setSheetOpen(true)
  }

  const renderNodeQuickActions = (n: ProxyNode) => (
    <div className="inline-flex items-center gap-0.5 shrink-0">
      <button
        type="button"
        title="二维码"
        aria-label="二维码"
        onClick={() => setQrNode({ name: n.name, uri: buildNodeShareUri(n) })}
        className="p-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
      >
        <QrCode className="h-3.5 w-3.5" />
      </button>
      <button
        type="button"
        title="复制"
        aria-label="复制"
        onClick={() => handleCopyNode(n)}
        className="p-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
      >
        <Copy className="h-3.5 w-3.5" />
      </button>
      {!n.subscription_id && (
        <button
          type="button"
          title="克隆"
          aria-label="克隆"
          onClick={() => handleCloneNode(n)}
          className="p-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
        >
          <CopyPlus className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  )

  const renderLatencyBadge = (n: ProxyNode) => {
    if (
      n.last_latency_ms === null ||
      n.last_latency_ms === undefined ||
      (n.last_latency_ms < 0 && n.last_probe_error?.includes('UDP'))
    ) {
      return <span className="text-xs font-mono text-muted-foreground">未测</span>
    }
    const probeTime = formatProbeTime(n.last_probed_at)
    if (n.last_latency_ms < 0) {
      return (
        <div className="flex items-center gap-2 whitespace-nowrap">
          {probeTime && <span className="text-[11px] font-mono tabular-nums text-muted-foreground">{probeTime}</span>}
          <Badge variant="red" className="font-mono" title={n.last_probe_error || '超时'}>
            超时
          </Badge>
        </div>
      )
    }
    const v = n.last_latency_ms < 150 ? 'emerald' : n.last_latency_ms <= 400 ? 'amber' : 'red'
    return (
      <div className="flex items-center gap-2 whitespace-nowrap">
        {probeTime && <span className="text-[11px] font-mono tabular-nums text-muted-foreground">{probeTime}</span>}
        <Badge variant={v} className="font-mono tabular-nums" title={`模式: ${n.last_probe_mode || '-'}`}>
          {n.last_latency_ms} ms
        </Badge>
      </div>
    )
  }

  // TanStack Table column definitions
  const columns = useMemo<ColumnDef<ProxyNode>[]>(
    () => [
      {
        id: 'drag',
        header: () => <span className="sr-only">排序</span>,
        cell: ({ row }) => (
          <button
            type="button"
            disabled={!isReorderEnabled}
            title={isReorderEnabled ? '拖拽排序' : '筛选或排序状态下暂不支持拖拽排序'}
            aria-label={`拖拽排序 ${row.original.name}`}
            {...nodeDrag.getHandleProps(row.original.id)}
            className={`p-0.5 rounded transition-colors ${
              isReorderEnabled
                ? 'text-muted-foreground/70 hover:text-foreground hover:bg-muted cursor-grab active:cursor-grabbing'
                : 'text-muted-foreground/30 cursor-not-allowed'
            }`}
          >
            <GripVertical className="h-3.5 w-3.5" />
          </button>
        ),
      },
      {
        accessorKey: 'name',
        header: () => (
          <div className="inline-flex items-center gap-1.5">
            <span>名称</span>
            <span
              aria-hidden={selectedIds.length === 0}
              className={`inline-flex items-center justify-center min-w-[20px] h-[18px] px-1 rounded bg-blue-600 text-white text-[10px] font-mono font-semibold tabular-nums transition-opacity ${
                selectedIds.length > 0 ? 'opacity-100 visible' : 'opacity-0 invisible'
              }`}
            >
              {selectedIds.length > 0 ? selectedIds.length : 0}
            </span>
          </div>
        ),
        cell: ({ row }) => (
          <div className="min-w-[200px] max-w-[300px]">
            <div className="flex items-center gap-1.5">
              {renderNodeQuickActions(row.original)}
              <span className="font-medium text-foreground truncate" title={row.original.name}>
                {row.original.name}
              </span>
            </div>
          </div>
        ),
      },
      {
        id: 'region',
        header: '地区',
        cell: ({ row }) => {
          const code = row.original.effective_region || 'OTHER'
          const info = regionMap[code]
          return (
            <Badge variant={row.original.region_override ? 'default' : 'slate'} className="font-mono whitespace-nowrap">
              <span>{info?.flag || '🌐'}</span>
              <span>{code}</span>
            </Badge>
          )
        },
      },
      {
        accessorKey: 'protocol',
        header: '协议',
        cell: ({ row }) => (
          <span
            className={`inline-flex rounded px-1.5 py-0.5 text-[11px] font-semibold font-mono uppercase ${
              PROTO_COLORS[row.original.protocol] || 'bg-slate-200 text-slate-700'
            }`}
          >
            {row.original.protocol === 'hysteria2' ? 'HY2' : row.original.protocol}
          </span>
        ),
      },
      {
        id: 'endpoint',
        header: '地址',
        cell: ({ row }) => (
          <span className="font-mono tabular-nums text-xs text-muted-foreground whitespace-nowrap">
            {row.original.server}:{row.original.port}
          </span>
        ),
      },
      {
        id: 'latency',
        header: () => <div className="text-center">延迟</div>,
        cell: ({ row }) => <div className="min-w-[165px]">{renderLatencyBadge(row.original)}</div>,
      },
      {
        id: 'enabled',
        header: '启用',
        cell: ({ row }) => (
          <Switch
            checked={row.original.enabled}
            onCheckedChange={(checked) => toggleNodeMutation.mutate({ id: row.original.id, enabled: checked })}
          />
        ),
      },
      {
        id: 'select',
        header: () => (
          <div className="flex items-center justify-center">
            <input
              type="checkbox"
              aria-label="全选自建节点"
              className="rounded border-input accent-blue-600"
              checked={manualNodes.length > 0 && selectedIds.length === manualNodes.length}
              onChange={toggleSelectAll}
            />
          </div>
        ),
        cell: ({ row }) => (
          <div className="flex items-center justify-center">
            <input
              type="checkbox"
              aria-label={`选择节点 ${row.original.name}`}
              className="rounded border-input accent-blue-600"
              checked={selectedIds.includes(row.original.id)}
              onChange={() => toggleSelectOne(row.original.id)}
            />
          </div>
        ),
      },
      {
        id: 'actions',
        header: () => {
          const disabled = selectedIds.length === 0 || batchMutation.isPending
          return (
            <div className="flex items-center justify-start gap-1">
              <button
                type="button"
                disabled={disabled}
                onClick={() => batchMutation.mutate({ ids: selectedIds, action: 'enable' })}
                className="px-1.5 py-0.5 rounded border border-border bg-background text-[11px] font-normal text-foreground hover:bg-muted disabled:opacity-40 disabled:pointer-events-none"
              >
                启用
              </button>
              <button
                type="button"
                disabled={disabled}
                onClick={() => batchMutation.mutate({ ids: selectedIds, action: 'disable' })}
                className="px-1.5 py-0.5 rounded border border-border bg-background text-[11px] font-normal text-foreground hover:bg-muted disabled:opacity-40 disabled:pointer-events-none"
              >
                禁用
              </button>
              <button
                type="button"
                disabled={disabled}
                onClick={() => {
                  if (window.confirm(`确定删除选中的 ${selectedIds.length} 个节点？`)) {
                    batchMutation.mutate({ ids: selectedIds, action: 'delete' })
                  }
                }}
                className="px-1.5 py-0.5 rounded border border-rose-300 dark:border-rose-800 bg-background text-[11px] font-normal text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 disabled:pointer-events-none"
              >
                删除
              </button>
            </div>
          )
        },
        cell: ({ row }) => {
          const tcpUnsupported = probeMode === 'tcping' && !supportsTCPing(row.original.protocol)
          return (
            <div className="flex items-center justify-start gap-0.5">
              <Button
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                title={tcpUnsupported ? '当前协议不支持 TCP 测速，请切换至「真实延迟」' : '测延迟'}
                disabled={!!probing || tcpUnsupported}
                onClick={() => triggerProbe([row.original.id], false)}
              >
                <Zap className="h-3.5 w-3.5 text-amber-500" />
              </Button>
            <Button
              size="icon"
              variant="ghost"
              className="h-7 w-7"
              title="测延迟 + 带宽"
              disabled={!!probing}
              onClick={() => triggerProbe([row.original.id], true)}
            >
              <Gauge className="h-3.5 w-3.5 text-blue-500" />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              className="h-7 w-7"
              title="编辑节点"
              onClick={() => {
                setEditingNode(row.original)
                setCloneNode(null)
                setSheetMode('form')
                setSheetOpen(true)
              }}
            >
              <Pencil className="h-3.5 w-3.5" />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              className="h-7 w-7"
              title="删除节点"
              onClick={() => {
                if (window.confirm(`确认删除节点「${row.original.name}」？`)) {
                  deleteNodeMutation.mutate(row.original.id)
                }
              }}
            >
              <Trash2 className="h-3.5 w-3.5 text-rose-500" />
            </Button>
          </div>
          )
        },
      },
    ],
    [manualNodes, selectedIds, regionMap, probing, probeMode, batchMutation.isPending, isReorderEnabled],
  )

  const table = useReactTable({
    data: manualNodes,
    columns,
    getCoreRowModel: getCoreRowModel(),
  })

  const toggleAllSubs = (expand: boolean) => {
    const next: Record<number, boolean> = {}
    for (const s of subscriptions) {
      next[s.id] = expand
    }
    setExpandedSubs(next)
  }

  return (
    <div data-ui="节点页" className="space-y-2.5">
      <div data-ui="节点页/自建节点/工具栏" className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 text-sm">
          <span className="font-semibold text-foreground">自建节点</span>
          <Badge variant="slate" className="font-mono">{manualNodes.length}</Badge>
        </div>

        <div className="flex-1 flex items-center justify-center min-w-0">
          {probing && (
            <div className="inline-flex items-center gap-2 rounded-md border border-amber-500/30 bg-amber-50/80 dark:bg-amber-950/30 px-2.5 py-1 text-xs">
              <Loader2 className="h-3.5 w-3.5 animate-spin text-amber-600 dark:text-amber-400 shrink-0" />
              <span className="text-foreground/90 whitespace-nowrap">
                {probing.mode === 'tcping' ? 'TCP 测速中' : '真实延迟测速中'}
              </span>
              <span className="font-mono tabular-nums font-semibold text-amber-700 dark:text-amber-300">
                {probing.completed} / {probing.total}
              </span>
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex h-7 items-center rounded-md border border-border overflow-hidden text-[11px] font-medium shadow-sm">
            <button
              type="button"
              onClick={() => setProbeMode('tcping')}
              className={`h-full px-2.5 transition-colors ${
                probeMode === 'tcping'
                  ? 'bg-amber-500 text-white'
                  : 'bg-background text-foreground hover:bg-muted'
              }`}
            >
              TCP
            </button>
            <button
              type="button"
              onClick={() => {
                if (probeStatus?.mihomo_available) {
                  setProbeMode('proxy_http')
                } else {
                  navigate('/settings')
                }
              }}
              title={probeStatus?.mihomo_available ? '使用 mihomo 内核测试真代理 204 延迟' : '未检查到mihomo,前往修复'}
              className={`h-full px-2.5 border-l border-border transition-colors ${
                !probeStatus?.mihomo_available
                  ? 'bg-muted/70 text-muted-foreground/70 cursor-pointer'
                  : probeMode === 'proxy_http'
                    ? 'bg-amber-500 text-white'
                    : 'bg-background text-foreground hover:bg-muted'
              }`}
            >
              真实延迟
            </button>
          </div>
          <Button
            size="sm"
            disabled={!!probing || manualNodes.length === 0}
            onClick={() => triggerProbe(selectedIds.length ? selectedIds : manualNodes.map((n) => n.id), false)}
          >
            {probing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Zap className="h-3.5 w-3.5" />}
            延迟测试
          </Button>
          <Button
            size="sm"
            onClick={() => {
              setEditingNode(null)
              setCloneNode(null)
              setSheetMode('form')
              setSheetOpen(true)
            }}
          >
            <Plus className="h-3.5 w-3.5" />
            添加节点
          </Button>
        </div>
      </div>

          {/* Unified Filter Bar & Nodes Table */}
          <Card data-ui="节点页/自建节点/表格卡片">
            <div className="p-2.5 border-b border-border flex flex-wrap items-center gap-2">
              <div className="relative flex-1 min-w-[180px]">
                <Search className="h-3.5 w-3.5 text-muted-foreground absolute left-2.5 top-2.5" />
                <Input
                  placeholder="搜索节点名或服务器地址..."
                  className="pl-8 h-8 text-xs"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </div>
              <SelectNative className="w-32 h-8 text-xs" value={filterRegion} onChange={(e) => setFilterRegion(e.target.value)}>
                <option value="ALL">全部地区</option>
                {regions.map((r) => (
                  <option key={r.code} value={r.code}>
                    {r.flag} {r.name_zh} ({r.code})
                  </option>
                ))}
              </SelectNative>
              <SelectNative className="w-32 h-8 text-xs" value={filterProto} onChange={(e) => setFilterProto(e.target.value)}>
                <option value="all">全部协议</option>
                {PROTOCOLS.map((p) => (
                  <option key={p} value={p}>
                    {protocolLabel(p)}
                  </option>
                ))}
              </SelectNative>
              <SelectNative className="w-32 h-8 text-xs" value={filterEnabled} onChange={(e) => setFilterEnabled(e.target.value)}>
                <option value="all">全部状态</option>
                <option value="true">已启用</option>
                <option value="false">已禁用</option>
              </SelectNative>
              <SelectNative
                className="w-32 h-8 text-xs"
                value={`${sortBy}:${sortOrder}`}
                onChange={(e) => {
                  const [s, o] = e.target.value.split(':')
                  setSortBy(s)
                  setSortOrder(o)
                }}
              >
                <option value="id:ASC">默认排序</option>
                <option value="latency:ASC">延迟从低到高</option>
                <option value="speed:DESC">带宽从高到低</option>
                <option value="name:ASC">名称 A-Z</option>
              </SelectNative>
            </div>

            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  {table.getHeaderGroups().map((hg) => (
                    <tr key={hg.id} className="border-b border-border text-xs text-muted-foreground text-left">
                      {hg.headers.map((header) => (
                        <th key={header.id} className="px-2.5 py-2 font-medium whitespace-nowrap">
                          {header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())}
                        </th>
                      ))}
                    </tr>
                  ))}
                </thead>
                <tbody className="divide-y divide-border/60">
                  {nodesLoading ? (
                    <tr>
                      <td colSpan={columns.length} className="py-8 text-center text-muted-foreground text-xs">
                        加载节点列表中...
                      </td>
                    </tr>
                  ) : manualNodes.length === 0 ? (
                    <tr>
                      <td colSpan={columns.length} className="py-8 text-center text-muted-foreground text-xs">
                        暂无数据
                      </td>
                    </tr>
                  ) : (
                    table.getRowModel().rows.map((row) => (
                      <tr
                        key={row.id}
                        {...nodeDrag.getRowProps(row.original.id)}
                        className={`hover:bg-muted/40 transition-colors ${
                          nodeDrag.draggingId === row.original.id ? 'opacity-50' : ''
                        } ${
                          nodeDrag.dragOverId === row.original.id &&
                          nodeDrag.draggingId !== null &&
                          nodeDrag.draggingId !== row.original.id
                            ? 'bg-blue-500/10'
                            : ''
                        }`}
                      >
                        {row.getVisibleCells().map((cell) => (
                          <td key={cell.id} className="px-2.5 py-1.5 align-middle">
                            {flexRender(cell.column.columnDef.cell, cell.getContext())}
                          </td>
                        ))}
                      </tr>
                    ))
                  )}
                </tbody>
              </table>
            </div>
          </Card>
      {/* Subscription Grouped Read-only Nodes */}
      <div className="space-y-2 pt-1">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm">
            <Rss className="h-4 w-4 text-blue-600 dark:text-blue-400" />
            <span className="font-semibold text-foreground">来自订阅</span>
            <Badge variant="slate" className="font-mono">{subscriptions.length}</Badge>
            <Button
              data-ui="节点页/订阅/添加按钮"
              size="sm"
              variant="outline"
              onClick={() => {
                setEditingSub(null)
                setSubDialogOpen(true)
              }}
            >
              <Plus className="h-3.5 w-3.5" />
              添加订阅
            </Button>
          </div>
          {subscriptions.length > 0 && (
            <div className="flex items-center gap-2">
              <Button size="sm" variant="outline" onClick={() => toggleAllSubs(true)}>
                全部展开
              </Button>
              <Button size="sm" variant="outline" onClick={() => toggleAllSubs(false)}>
                全部收起
              </Button>
            </div>
          )}
        </div>

        {subsLoading ? (
          <div className="py-8 text-center text-muted-foreground text-sm">加载订阅源中...</div>
        ) : subscriptions.length === 0 ? (
          <Card>
            <CardContent className="py-10 text-center space-y-2">
              <Rss className="h-8 w-8 text-muted-foreground/40 mx-auto" />
              <p className="text-sm text-muted-foreground">暂无数据</p>
            </CardContent>
          </Card>
        ) : (
          <div className="space-y-2">
            {subscriptions.map((sub) => {
              const subNodes = subNodesMap[sub.id] || []
              const expanded = !!expandedSubs[sub.id]
              const used = (sub.userinfo?.upload || 0) + (sub.userinfo?.download || 0)
              const total = sub.userinfo?.total || 0
              const remaining = sub.userinfo?.remaining || 0
              const formatGB = (bytes: number) => `${(bytes / (1024 * 1024 * 1024)).toFixed(2)}GB`
              const formatDateYMD = (input?: string | number | null) => {
                if (!input) return null
                const d = typeof input === 'number' ? new Date(input * 1000) : new Date(input)
                if (Number.isNaN(d.getTime())) return null
                return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
              }
              const expireDate = formatDateYMD(sub.userinfo?.expire)
              const syncedDate = formatDateYMD(sub.last_synced_at)
              const trafficText =
                total > 0
                  ? `剩余 ${formatGB(Math.max(0, total - used))} | 总共 ${formatGB(total)}`
                  : remaining > 0
                    ? `剩余 ${formatGB(remaining)}`
                    : ''

              return (
                <Card key={sub.id} data-ui="节点页/订阅/分组行" className={!sub.enabled ? 'opacity-70' : ''}>
                  <div className="px-3 py-2 flex items-center justify-between gap-2">
                    <button
                      type="button"
                      className="flex items-center gap-2 text-left min-w-0 flex-1"
                      onClick={() => setExpandedSubs((prev) => ({ ...prev, [sub.id]: !prev[sub.id] }))}
                    >
                      {/* 名称和节点计数 (左对齐) */}
                      <div data-ui="节点页/订阅/名称计数" className="flex items-center gap-2 min-w-0 flex-1">
                        {expanded ? (
                          <ChevronDown className="h-4 w-4 text-muted-foreground shrink-0" />
                        ) : (
                          <ChevronRight className="h-4 w-4 text-muted-foreground shrink-0" />
                        )}
                        <span className="font-semibold text-sm truncate">{sub.name}</span>
                        <Badge variant="slate" className="font-mono shrink-0">{sub.node_count} 节点</Badge>
                      </div>

                      {/* 剩余流量 (定宽) */}
                      <span
                        data-ui="节点页/订阅/剩余流量"
                        className="hidden xl:inline-block w-[200px] shrink-0 whitespace-nowrap text-xs font-mono text-muted-foreground tabular-nums truncate"
                        title={trafficText || undefined}
                      >
                        {trafficText}
                      </span>

                      {/* 到期时间 (定宽) */}
                      <span
                        data-ui="节点页/订阅/到期时间"
                        className="hidden lg:inline-block w-[118px] shrink-0 whitespace-nowrap text-xs font-mono text-muted-foreground tabular-nums"
                      >
                        {expireDate ? `| 到期 ${expireDate}` : ''}
                      </span>

                      {/* 最近拉取时间 (定宽) */}
                      <span
                        data-ui="节点页/订阅/同步时间"
                        className="hidden md:inline-block w-[118px] shrink-0 whitespace-nowrap text-xs font-mono text-muted-foreground tabular-nums"
                      >
                        {syncedDate ? `| 同步 ${syncedDate}` : ''}
                      </span>

                      {/* 状态 (定宽) */}
                      <span data-ui="节点页/订阅/状态" className="hidden sm:inline-flex w-[58px] shrink-0 justify-center whitespace-nowrap">
                        {sub.status === 'ok' ? (
                          <Badge variant="emerald" className="gap-1">
                            成功
                          </Badge>
                        ) : sub.status === 'error' ? (
                          <Badge variant="red" className="gap-1">
                            失败
                          </Badge>
                        ) : (
                          <Badge variant="slate">{sub.status === 'syncing' ? '同步中' : '待同步'}</Badge>
                        )}
                      </span>
                    </button>

                    <div className="flex items-center gap-1.5 shrink-0">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          setEditingSub(sub)
                          setSubDialogOpen(true)
                        }}
                      >
                        <Pencil className="h-3.5 w-3.5" />
                        编辑
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={syncSubMutation.isPending && syncSubMutation.variables === sub.id}
                        onClick={() => syncSubMutation.mutate(sub.id)}
                      >
                        <RefreshCw
                          className={`h-3.5 w-3.5 ${
                            syncSubMutation.isPending && syncSubMutation.variables === sub.id ? 'animate-spin' : ''
                          }`}
                        />
                        同步
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!!probing || subNodes.length === 0}
                        onClick={() => triggerProbe(subNodes.map((n) => n.id), false)}
                      >
                        <Zap className="h-3.5 w-3.5 text-amber-500" />
                        延迟测试
                      </Button>
                    </div>
                  </div>

                  {sub.last_error && (
                    <div className="mx-4 mb-3 rounded bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900 px-2.5 py-1.5 text-xs text-rose-700 dark:text-rose-300">
                      {sub.last_error}
                    </div>
                  )}

                  {expanded && (
                    <div className="border-t border-border overflow-x-auto">
                      {subNodes.length === 0 ? (
                        <div className="py-6 text-center text-xs text-muted-foreground">当前筛选条件下暂无节点</div>
                      ) : (
                        <table className="w-full text-xs">
                          <thead>
                            <tr className="border-b border-border bg-muted/30 text-xs text-muted-foreground text-left">
                              <th className="px-3 py-1.5 font-medium">名称</th>
                              <th className="px-2.5 py-1.5 font-medium">协议</th>
                              <th className="px-2.5 py-1.5 font-medium">地区</th>
                              <th className="px-2.5 py-1.5 font-medium">地址</th>
                              <th className="px-2.5 py-1.5 font-medium text-center">延迟</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-border/50">
                            {subNodes.map((n) => {
                              const reg = n.region_override || n.auto_region
                              const info = regionMap[reg]
                              return (
                                <tr key={n.id} className={`hover:bg-muted/30 ${!n.enabled ? 'opacity-55' : ''}`}>
                                  <td className="px-3 py-1.5 max-w-[300px]">
                                    <div className="flex items-center gap-1.5">
                                      {renderNodeQuickActions(n)}
                                      <span className="font-medium truncate" title={n.name}>
                                        {n.name}
                                      </span>
                                    </div>
                                  </td>
                                  <td className="px-2.5 py-1.5">
                                    <span
                                      className={`inline-flex items-center rounded px-1.5 py-0.5 text-[11px] font-mono font-semibold uppercase ${
                                        PROTO_COLORS[n.protocol] || 'bg-slate-100 text-slate-700'
                                      }`}
                                    >
                                      {protocolLabel(n.protocol)}
                                    </span>
                                  </td>
                                  <td className="px-2.5 py-1.5 text-xs whitespace-nowrap">
                                    {info ? `${info.flag} ${info.name_zh}` : reg || '🌐 其他'}
                                  </td>
                                  <td className="px-2.5 py-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                                    {n.server}:{n.port}
                                  </td>
                                  <td className="px-2.5 py-1.5">{renderLatencyBadge(n)}</td>
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      )}
                    </div>
                  )}
                </Card>
              )
            })}
          </div>
        )}
      </div>

      {/* Node Add/Edit/Import Sheet */}
      <NodeDrawerSheet
        open={sheetOpen}
        onOpenChange={(open) => {
          setSheetOpen(open)
          if (!open) setCloneNode(null)
        }}
        initialMode={sheetMode}
        editingNode={editingNode}
        cloneNode={cloneNode}
        regions={regions}
        onSuccess={() => {
          qc.invalidateQueries({ queryKey: ['nodes'] })
          qc.invalidateQueries({ queryKey: ['dashboard'] })
        }}
      />

      {/* Node Share QR Code Dialog */}
      <Dialog open={!!qrNode} onOpenChange={(o) => !o && setQrNode(null)}>
        <DialogContent data-ui="节点页/二维码弹窗" className="max-w-sm text-center">
          <DialogHeader>
            <DialogTitle className="truncate pr-6">{qrNode?.name || '节点二维码'}</DialogTitle>
            <DialogDescription>使用支持对应协议的代理客户端扫码导入</DialogDescription>
          </DialogHeader>
          {qrNode && (
            <div className="flex flex-col items-center gap-3 py-2">
              <div className="rounded-xl bg-white p-4 shadow-sm border border-slate-200">
                <QRCodeSVG value={qrNode.uri} size={200} />
              </div>
              <code className="w-full text-[11px] font-mono bg-muted px-2.5 py-1.5 rounded break-all max-h-24 overflow-y-auto text-left">
                {qrNode.uri}
              </code>
              <Button
                size="sm"
                variant="outline"
                onClick={async () => {
                  await copyToClipboard(qrNode.uri)
                  toast('已复制节点链接', { type: 'success' })
                }}
              >
                <Copy className="h-3.5 w-3.5" />
                复制链接
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>

      {/* Subscription Add/Edit Dialog */}
      <SubscriptionFormDialog
        open={subDialogOpen}
        onOpenChange={setSubDialogOpen}
        editingSub={editingSub}
        onDelete={(sub) => {
          if (window.confirm(`确认删除订阅「${sub.name}」及其同步的所有节点？`)) {
            deleteSubMutation.mutate(sub.id)
            setSubDialogOpen(false)
          }
        }}
        onSuccess={() => {
          qc.invalidateQueries({ queryKey: ['subscriptions'] })
          qc.invalidateQueries({ queryKey: ['nodes'] })
        }}
      />
    </div>
  )
}

// --- Right Sheet for Manual Node Form & Batch Paste Import ---

function NodeDrawerSheet({
  open,
  onOpenChange,
  initialMode,
  editingNode,
  cloneNode,
  regions,
  onSuccess,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  initialMode: 'form' | 'import'
  editingNode: ProxyNode | null
  cloneNode?: ProxyNode | null
  regions: RegionInfo[]
  onSuccess: () => void
}) {
  const { toast } = useToast()
  const [tab, setTab] = useState<'form' | 'import'>(initialMode)

  // Form state
  const [name, setName] = useState('')
  const [protocol, setProtocol] = useState('http')
  const [server, setServer] = useState('')
  const [port, setPort] = useState(8080)
  const [regionOverride, setRegionOverride] = useState('')
  const [cfg, setCfg] = useState<CanonicalNodeConfig>({ tls: false, network: 'tcp', udp: true })
  const [singleUri, setSingleUri] = useState('')
  const [parsingUri, setParsingUri] = useState(false)

  // Import state
  const [importText, setImportText] = useState('')
  const [importPrefix, setImportPrefix] = useState('')
  const [importRegion, setImportRegion] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    const source = editingNode || cloneNode
    setTab(source ? 'form' : initialMode)
    if (source) {
      setName(editingNode ? source.name : `${source.name} - 副本`)
      setProtocol(source.protocol)
      setServer(source.server)
      setPort(source.port)
      setRegionOverride(source.region_override || '')
      setCfg({ ...source.config })
      setSingleUri('')
    } else {
      setName('')
      setProtocol('http')
      setServer('')
      setPort(8080)
      setRegionOverride('')
      setCfg({ tls: false, network: 'tcp', udp: true })
      setSingleUri('')
      setImportText('')
      setImportPrefix('')
      setImportRegion('')
    }
  }, [editingNode, cloneNode, initialMode, open])

  const handleParseSingle = async () => {
    const raw = singleUri.trim()
    if (!raw) {
      toast('请输入分享地址或 Clash 配置', { type: 'error' })
      return
    }
    setParsingUri(true)
    try {
      const res = await api.post<{
        item: {
          name: string
          protocol: string
          server: string
          port: number
          auto_region: string
          config: CanonicalNodeConfig
        }
        total?: number
      }>('/api/nodes/parse', { content: singleUri })
      const item = res.item
      setName(item.name || '')
      setProtocol(item.protocol || 'http')
      setServer(item.server || '')
      setPort(item.port || 443)
      setCfg({ network: 'tcp', udp: true, ...(item.config || {}) })
      if (item.auto_region && item.auto_region !== 'OTHER') {
        setRegionOverride(item.auto_region)
      }
      if ((res.total ?? 1) > 1) {
        toast(`共解析到 ${res.total} 个节点，已填充第 1 个（批量导入请切换至批量导入）`, { type: 'info' })
      } else {
        toast('已解析并填充表单', { type: 'success' })
      }
    } catch (err: any) {
      toast('解析失败', { type: 'error', description: err.message })
    } finally {
      setParsingUri(false)
    }
  }

  const handleSaveNode = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const payload = {
        name,
        protocol,
        server,
        port: Number(port),
        region_override: regionOverride,
        config: cfg,
      }
      if (editingNode) {
        await api.put(`/api/nodes/${editingNode.id}`, payload)
        toast('已更新', { type: 'success' })
      } else {
        await api.post('/api/nodes', payload)
        toast('创建成功', { type: 'success' })
      }
      onSuccess()
      onOpenChange(false)
    } catch (err: any) {
      toast('保存失败', { type: 'error', description: err.message })
    } finally {
      setSaving(false)
    }
  }

  const handleImport = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const res = await api.post<{ imported: number; warnings?: string[] }>('/api/nodes/import', {
        content: importText,
        name_prefix: importPrefix,
        region_override: importRegion,
      })
      toast(`成功导入 ${res.imported} 个节点`, {
        type: 'success',
        description: res.warnings?.length ? `有 ${res.warnings.length} 条解析跳过提示` : undefined,
      })
      onSuccess()
      onOpenChange(false)
    } catch (err: any) {
      toast('导入失败', { type: 'error', description: err.message })
    } finally {
      setSaving(false)
    }
  }

  const renderFormRow = (label: string, hint: string | undefined, control: React.ReactNode) => (
    <div className="grid grid-cols-[72px_1fr] items-center gap-2">
      <label className="text-xs font-medium text-muted-foreground flex items-center justify-start gap-1 text-left">
        <span>{label}</span>
        {hint && (
          <span className="relative inline-flex items-center group">
            <HelpCircle className="h-3.5 w-3.5 text-muted-foreground/70 hover:text-foreground cursor-help" />
            <span
              role="tooltip"
              className="pointer-events-none absolute left-0 bottom-full mb-1.5 z-50 w-max max-w-[220px] rounded-md bg-slate-900 px-2 py-1 text-[11px] font-normal leading-snug text-white shadow-md opacity-0 invisible transition-all duration-100 delay-75 group-hover:opacity-100 group-hover:visible dark:bg-slate-800"
            >
              {hint}
            </span>
          </span>
        )}
      </label>
      <div className="min-w-0">{control}</div>
    </div>
  )

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent>
        <SheetHeader>
          <SheetTitle>{editingNode ? '编辑节点' : '添加节点'}</SheetTitle>
          <SheetDescription>
            {editingNode ? '修改协议参数或手动指定地区' : '支持单个录入或批量粘贴分享链接 / YAML / JSON'}
          </SheetDescription>
        </SheetHeader>

        {!editingNode && (
          <Tabs value={tab} onValueChange={(v) => setTab(v as 'form' | 'import')} className="mb-4">
            <TabsList className="grid w-full grid-cols-2">
              <TabsTrigger value="form">单个节点</TabsTrigger>
              <TabsTrigger value="import">批量导入</TabsTrigger>
            </TabsList>
          </Tabs>
        )}

        {tab === 'form' ? (
          <form onSubmit={handleSaveNode} className="space-y-3 text-sm">
            {!editingNode && (
              <div className="rounded-lg border border-border bg-muted/30 p-2.5 flex items-start gap-2">
                <Textarea
                  rows={3}
                  className="font-mono text-xs min-h-[60px]"
                  value={singleUri}
                  onChange={(e) => setSingleUri(e.target.value)}
                  placeholder="粘贴单条分享地址(vless://)或者Clash配置"
                />
                <Button type="button" size="sm" variant="outline" disabled={parsingUri} onClick={handleParseSingle} className="shrink-0">
                  {parsingUri ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
                  导入
                </Button>
              </div>
            )}

            <div className="space-y-2.5">
              {renderFormRow(
                '名称',
                undefined,
                <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 🇭🇰 香港 01" required />,
              )}
              {renderFormRow(
                '协议',
                undefined,
                <SelectNative
                  value={protocol}
                  onChange={(e) => {
                    const nextProto = e.target.value
                    setProtocol(nextProto)
                    if (!editingNode) {
                      const defaultTLS = ['vless', 'trojan', 'hysteria2', 'tuic'].includes(nextProto)
                      const defaultPort = nextProto === 'socks5' ? 1080 : nextProto === 'http' ? 8080 : nextProto === 'ss' ? 8388 : 443
                      setPort(defaultPort)
                      setCfg((prev) => ({ ...prev, tls: defaultTLS }))
                    }
                  }}
                >
                  {PROTOCOLS.map((p) => (
                    <option key={p} value={p}>
                      {protocolLabel(p)}
                    </option>
                  ))}
                </SelectNative>,
              )}
              {renderFormRow(
                '地区',
                '留空时按名称与地址自动识别归属地区',
                <SelectNative value={regionOverride} onChange={(e) => setRegionOverride(e.target.value)}>
                  <option value="">自动识别</option>
                  {regions.map((r) => (
                    <option key={r.code} value={r.code}>
                      {r.flag} {r.name_zh} ({r.code})
                    </option>
                  ))}
                </SelectNative>,
              )}
              {renderFormRow(
                '地址',
                undefined,
                <Input className="font-mono" value={server} onChange={(e) => setServer(e.target.value)} placeholder="hk.example.com" required />,
              )}
              {renderFormRow(
                '端口',
                undefined,
                <Input
                  type="number"
                  className="font-mono tabular-nums"
                  value={port}
                  onChange={(e) => setPort(Number(e.target.value))}
                  required
                />,
              )}
            </div>

            {/* Protocol-specific fields */}
            <div className="rounded-lg border border-border bg-muted/30 p-3.5 space-y-2.5">
              <div className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                协议参数 ({protocolLabel(protocol)})
              </div>

              {(protocol === 'vless' || protocol === 'vmess' || protocol === 'tuic') &&
                renderFormRow(
                  'UUID',
                  undefined,
                  <Input
                    className="font-mono"
                    value={cfg.uuid || ''}
                    onChange={(e) => setCfg({ ...cfg, uuid: e.target.value })}
                    placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
                  />,
                )}

              {(protocol === 'trojan' || protocol === 'ss' || protocol === 'hysteria2' || protocol === 'tuic' || protocol === 'socks5' || protocol === 'http') && (
                <>
                  {(protocol === 'socks5' || protocol === 'http') &&
                    renderFormRow(
                      '用户名',
                      undefined,
                      <Input className="font-mono" value={cfg.username || ''} onChange={(e) => setCfg({ ...cfg, username: e.target.value })} placeholder="可选" />,
                    )}
                  {renderFormRow(
                    '密码',
                    undefined,
                    <Input className="font-mono" value={cfg.password || ''} onChange={(e) => setCfg({ ...cfg, password: e.target.value })} placeholder={protocol === 'socks5' || protocol === 'http' ? '可选' : ''} />,
                  )}
                </>
              )}

              {(protocol === 'ss' || protocol === 'vmess') && (
                <>
                  {renderFormRow(
                    '加密',
                    protocol === 'ss' ? '如 aes-256-gcm、chacha20-ietf-poly1305' : '如 auto、aes-128-gcm',
                    <Input
                      className="font-mono"
                      value={cfg.method || ''}
                      onChange={(e) => setCfg({ ...cfg, method: e.target.value })}
                      placeholder={protocol === 'ss' ? 'aes-256-gcm' : 'auto'}
                    />,
                  )}
                  {protocol === 'vmess' &&
                    renderFormRow(
                      'AlterID',
                      undefined,
                      <Input
                        type="number"
                        className="font-mono"
                        value={cfg.alter_id || 0}
                        onChange={(e) => setCfg({ ...cfg, alter_id: Number(e.target.value) })}
                      />,
                    )}
                </>
              )}

              {protocol === 'vless' && (
                <>
                  {renderFormRow(
                    'Flow',
                    '流控模式，如 xtls-rprx-vision',
                    <Input className="font-mono" value={cfg.flow || ''} onChange={(e) => setCfg({ ...cfg, flow: e.target.value })} />,
                  )}
                  {renderFormRow(
                    '指纹',
                    'uTLS 指纹，如 chrome、firefox',
                    <Input className="font-mono" value={cfg.fingerprint || ''} onChange={(e) => setCfg({ ...cfg, fingerprint: e.target.value })} placeholder="chrome" />,
                  )}
                  {renderFormRow(
                    '公钥',
                    'Reality Public Key (pbk)',
                    <Input className="font-mono" value={cfg.reality_public_key || ''} onChange={(e) => setCfg({ ...cfg, reality_public_key: e.target.value })} />,
                  )}
                  {renderFormRow(
                    'Short ID',
                    'Reality Short ID (sid)',
                    <Input className="font-mono" value={cfg.reality_short_id || ''} onChange={(e) => setCfg({ ...cfg, reality_short_id: e.target.value })} />,
                  )}
                </>
              )}

              {protocol === 'hysteria2' && (
                <>
                  {renderFormRow(
                    '混淆',
                    'Obfs 类型，如 salamander',
                    <Input className="font-mono" value={cfg.obfs || ''} onChange={(e) => setCfg({ ...cfg, obfs: e.target.value })} placeholder="salamander" />,
                  )}
                  {renderFormRow(
                    '混淆密码',
                    undefined,
                    <Input className="font-mono" value={cfg.obfs_password || ''} onChange={(e) => setCfg({ ...cfg, obfs_password: e.target.value })} />,
                  )}
                  {renderFormRow(
                    '上行',
                    undefined,
                    <Input type="number" className="font-mono tabular-nums" value={cfg.up_mbps || ''} onChange={(e) => setCfg({ ...cfg, up_mbps: Number(e.target.value) || undefined })} placeholder="100 Mbps" />,
                  )}
                  {renderFormRow(
                    '下行',
                    undefined,
                    <Input type="number" className="font-mono tabular-nums" value={cfg.down_mbps || ''} onChange={(e) => setCfg({ ...cfg, down_mbps: Number(e.target.value) || undefined })} placeholder="200 Mbps" />,
                  )}
                  {renderFormRow(
                    '端口跳跃',
                    '多端口范围，如 20000-30000',
                    <Input className="font-mono" value={cfg.ports || ''} onChange={(e) => setCfg({ ...cfg, ports: e.target.value })} placeholder="20000-30000" />,
                  )}
                </>
              )}

              {protocol === 'tuic' && (
                <>
                  {renderFormRow(
                    '拥塞控制',
                    undefined,
                    <SelectNative value={cfg.congestion_control || 'bbr'} onChange={(e) => setCfg({ ...cfg, congestion_control: e.target.value })}>
                      <option value="bbr">bbr</option>
                      <option value="cubic">cubic</option>
                      <option value="new_reno">new_reno</option>
                    </SelectNative>,
                  )}
                  {renderFormRow(
                    'UDP 模式',
                    undefined,
                    <SelectNative value={cfg.udp_relay_mode || 'native'} onChange={(e) => setCfg({ ...cfg, udp_relay_mode: e.target.value })}>
                      <option value="native">native</option>
                      <option value="quic">quic</option>
                    </SelectNative>,
                  )}
                </>
              )}

              {(protocol === 'vmess' || protocol === 'trojan') &&
                renderFormRow(
                  '指纹',
                  '可选 uTLS 指纹，如 chrome',
                  <Input className="font-mono" value={cfg.fingerprint || ''} onChange={(e) => setCfg({ ...cfg, fingerprint: e.target.value })} placeholder="chrome" />,
                )}

              {(protocol === 'vless' || protocol === 'vmess' || protocol === 'trojan') && (
                <>
                  {renderFormRow(
                    '传输',
                    undefined,
                    <SelectNative value={cfg.network || 'tcp'} onChange={(e) => setCfg({ ...cfg, network: e.target.value })}>
                      <option value="tcp">TCP</option>
                      <option value="ws">WebSocket (ws)</option>
                      <option value="grpc">gRPC</option>
                      <option value="h2">HTTP/2 (h2)</option>
                      <option value="httpupgrade">HTTPUpgrade</option>
                    </SelectNative>,
                  )}
                  {renderFormRow(
                    cfg.network === 'grpc' ? '服务名' : '路径',
                    undefined,
                    <Input
                      className="font-mono"
                      value={cfg.network === 'grpc' ? cfg.service_name || '' : cfg.path || ''}
                      onChange={(e) =>
                        cfg.network === 'grpc'
                          ? setCfg({ ...cfg, service_name: e.target.value })
                          : setCfg({ ...cfg, path: e.target.value })
                      }
                    />,
                  )}
                  {(cfg.network === 'ws' || cfg.network === 'h2' || cfg.network === 'httpupgrade') &&
                    renderFormRow(
                      'Host',
                      undefined,
                      <Input className="font-mono" value={cfg.host || ''} onChange={(e) => setCfg({ ...cfg, host: e.target.value })} />,
                    )}
                </>
              )}

              {renderFormRow(
                'SNI',
                undefined,
                <Input className="font-mono" value={cfg.sni || ''} onChange={(e) => setCfg({ ...cfg, sni: e.target.value })} />,
              )}
              {renderFormRow(
                '安全',
                '开启 TLS 传输或跳过服务端证书校验',
                <div className="flex items-center gap-5 py-1">
                  <label className="flex items-center gap-2 text-xs">
                    <Switch checked={!!cfg.tls} onCheckedChange={(v) => setCfg({ ...cfg, tls: v })} />
                    TLS
                  </label>
                  <label className="flex items-center gap-2 text-xs">
                    <Switch checked={!!cfg.skip_cert_verify} onCheckedChange={(v) => setCfg({ ...cfg, skip_cert_verify: v })} />
                    跳过证书
                  </label>
                </div>,
              )}
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                取消
              </Button>
              <Button type="submit" disabled={saving}>
                {saving ? '保存中...' : editingNode ? '保存修改' : '创建'}
              </Button>
            </div>
          </form>
        ) : (
          <form onSubmit={handleImport} className="space-y-4">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">
                粘贴分享链接（每行一条）、Base64、Clash YAML 或 Sing-box JSON
              </label>
              <Textarea
                className="font-mono text-xs min-h-[220px]"
                value={importText}
                onChange={(e) => setImportText(e.target.value)}
                placeholder={'vless://...\nvmess://...\ntrojan://...\nhy2://...\n或直接粘贴 Clash proxies: YAML'}
                required
              />
            </div>
            <div className="space-y-2.5">
              {renderFormRow(
                '前缀',
                '可选，自动拼接到导入名称前',
                <Input value={importPrefix} onChange={(e) => setImportPrefix(e.target.value)} placeholder="如 [自建] " />,
              )}
              {renderFormRow(
                '地区',
                '留空时按名称与地址自动识别',
                <SelectNative value={importRegion} onChange={(e) => setImportRegion(e.target.value)}>
                  <option value="">自动识别</option>
                  {regions.map((r) => (
                    <option key={r.code} value={r.code}>
                      {r.flag} {r.name_zh} ({r.code})
                    </option>
                  ))}
                </SelectNative>,
              )}
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                取消
              </Button>
              <Button type="submit" disabled={saving}>
                {saving ? '解析导入中...' : '解析并导入'}
              </Button>
            </div>
          </form>
        )}
      </SheetContent>
    </Sheet>
  )
}

// --- Subscription Add/Edit Dialog ---

function SubscriptionFormDialog({
  open,
  onOpenChange,
  editingSub,
  onDelete,
  onSuccess,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  editingSub: Subscription | null
  onDelete?: (sub: Subscription) => void
  onSuccess: () => void
}) {
  const { toast } = useToast()
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [namePrefix, setNamePrefix] = useState('')
  const [userAgent, setUserAgent] = useState('v2rayN/6.45')
  const [fetchProxy, setFetchProxy] = useState('')
  const [syncIntervalMin, setSyncIntervalMin] = useState(360)
  const [enabled, setEnabled] = useState(true)
  const [syncNow, setSyncNow] = useState(true)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (editingSub) {
      setName(editingSub.name)
      setUrl(editingSub.url)
      setNamePrefix(editingSub.name_prefix || '')
      setUserAgent(editingSub.user_agent || 'v2rayN/6.45')
      setFetchProxy(editingSub.fetch_proxy || '')
      setSyncIntervalMin(editingSub.sync_interval_min || 0)
      setEnabled(editingSub.enabled)
      setSyncNow(false)
    } else {
      setName('')
      setUrl('')
      setNamePrefix('')
      setUserAgent('v2rayN/6.45')
      setFetchProxy('')
      setSyncIntervalMin(360)
      setEnabled(true)
      setSyncNow(true)
    }
  }, [editingSub, open])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const trimmedPrefix = namePrefix.trim()
    const prefixLen = Array.from(trimmedPrefix).length
    if (prefixLen < 1 || prefixLen > 6) {
      toast('节点名称前缀为必填项，且长度需在 1~6 个字符之间', { type: 'error' })
      return
    }
    setSaving(true)
    try {
      const payload = {
        name,
        url,
        name_prefix: trimmedPrefix,
        user_agent: userAgent,
        fetch_proxy: fetchProxy,
        sync_interval_min: Number(syncIntervalMin),
        enabled,
        sync_now: syncNow,
      }
      if (editingSub) {
        await api.put(`/api/subscriptions/${editingSub.id}`, payload)
        toast('订阅源已更新', { type: 'success' })
      } else {
        const res = await api.post<{ sync_error?: string }>('/api/subscriptions', payload)
        if (res.sync_error) {
          toast('订阅已创建，但首次拉取失败', { type: 'error', description: res.sync_error })
        } else {
          toast('订阅源已添加并同步', { type: 'success' })
        }
      }
      onSuccess()
      onOpenChange(false)
    } catch (err: any) {
      toast('保存失败', { type: 'error', description: err.message })
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-ui="节点页/订阅弹窗">
        <DialogHeader>
          <DialogTitle>{editingSub ? '编辑上游订阅源' : '添加上游订阅源'}</DialogTitle>
          <DialogDescription>支持 Base64、Clash/Mihomo YAML 及 Sing-box JSON 格式订阅，同步时保留手动地区覆写</DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-3.5 text-sm">
          <div className="space-y-1">
            <label className="text-xs font-medium text-muted-foreground">订阅名称</label>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 机场A" required />
          </div>
          <div className="space-y-1">
            <label className="text-xs font-medium text-muted-foreground">订阅地址 URL</label>
            <Input className="font-mono" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://..." required />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">
                节点名称前缀 <span className="text-rose-500">*</span>
              </label>
              <Input
                value={namePrefix}
                onChange={(e) => setNamePrefix(e.target.value)}
                placeholder="1~6 个字符，如 VPN07"
                minLength={1}
                maxLength={6}
                required
              />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">定时同步间隔 (分钟, 0=手动)</label>
              <Input
                type="number"
                className="font-mono tabular-nums"
                value={syncIntervalMin}
                onChange={(e) => setSyncIntervalMin(Number(e.target.value))}
              />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">User-Agent</label>
              <Input className="font-mono" value={userAgent} onChange={(e) => setUserAgent(e.target.value)} />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">拉取代理（可选）</label>
              <Input className="font-mono" value={fetchProxy} onChange={(e) => setFetchProxy(e.target.value)} placeholder="http://127.0.0.1:7890" />
            </div>
          </div>

          <div className="flex items-center gap-6 pt-1">
            <label className="flex items-center gap-2 text-xs">
              <Switch checked={enabled} onCheckedChange={setEnabled} />
              启用此订阅
            </label>
            {!editingSub && (
              <label className="flex items-center gap-2 text-xs">
                <Switch checked={syncNow} onCheckedChange={setSyncNow} />
                创建后立即同步
              </label>
            )}
          </div>

          <div className="flex items-center justify-between gap-2 pt-2">
            <div>
              {editingSub && onDelete && (
                <Button type="button" variant="destructive" onClick={() => onDelete(editingSub)}>
                  <Trash2 className="h-3.5 w-3.5" />
                  删除订阅
                </Button>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                取消
              </Button>
              <Button type="submit" disabled={saving}>
                {saving ? '处理中...' : editingSub ? '保存修改' : '添加订阅'}
              </Button>
            </div>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

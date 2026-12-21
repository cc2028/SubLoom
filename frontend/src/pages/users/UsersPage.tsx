import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import {
  Plus,
  Network,
  Copy,
  QrCode,
  RefreshCw,
  Trash2,
  Pencil,
  Save,
  Code2,
  SlidersHorizontal,
  Download,
  AlertTriangle,
  Lock,
  Unlock,
  ArrowRight,
  HelpCircle,
  Server,
  Check,
  Search,
  ExternalLink,
  GripVertical,
  Layers,
} from 'lucide-react'
import { api, getSubUrl } from '@/api/client'
import type {
  AppSettings,
  CompileResult,
  ListenerConfig,
  NodeGroup,
  User,
  UserBaseTemplate,
  UserListener,
  ProxyNode,
} from '@/types'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input, SelectNative, Textarea } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useToast } from '@/components/ui/toast'
import { cn, copyToClipboard } from '@/lib/utils'
import { useReorderableList } from '@/lib/useReorderableList'

export function UsersPage() {
  const { toast } = useToast()
  const qc = useQueryClient()

  const { data: usersData } = useQuery({
    queryKey: ['users'],
    queryFn: () => api.get<{ items: User[] }>('/api/users'),
  })
  const users = usersData?.items || []

  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: () => api.get<{ items: NodeGroup[] }>('/api/groups'),
  })
  const groups = groupsData?.items || []

  const { data: nodesData } = useQuery({
    queryKey: ['nodes-for-users'],
    queryFn: () => api.get<{ items: ProxyNode[] }>('/api/nodes?enabled=true'),
  })
  const nodes = nodesData?.items || []

  const { data: settingsData } = useQuery({
    queryKey: ['settings'],
    queryFn: () => api.get<{ settings: AppSettings }>('/api/settings'),
  })
  const defaultListenAddr = settingsData?.settings?.default_listen_addr || '127.0.0.1'
  const publicBaseOverride = settingsData?.settings?.public_base_url || ''

  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [detailTab, setDetailTab] = useState('template')
  const [previewTarget, setPreviewTarget] = useState<'mihomo' | 'singbox' | 'uri'>('mihomo')

  // Dialog states
  const [userMetaOpen, setUserMetaOpen] = useState(false)
  const [editingUserMeta, setEditingUserMeta] = useState<User | null>(null)
  const [qrUser, setQrUser] = useState<User | null>(null)
  const [qrTarget, setQrTarget] = useState<'auto' | 'mihomo' | 'singbox' | 'v2ray'>('auto')
  const [listenerDialogOpen, setListenerDialogOpen] = useState(false)
  const [editingListener, setEditingListener] = useState<UserListener | null>(null)
  const [extraGroupsDialogOpen, setExtraGroupsDialogOpen] = useState(false)
  const [extraNodesDialogOpen, setExtraNodesDialogOpen] = useState(false)
  const [nicknameTargetNode, setNicknameTargetNode] = useState<ProxyNode | null>(null)
  const [nicknameTargetGroup, setNicknameTargetGroup] = useState<NodeGroup | null>(null)
  const [ruleHelpOpen, setRuleHelpOpen] = useState(false)
  const prevUserIdRef = useRef<number | null>(null)
  const skipNextSyncRef = useRef(false)

  // Keep selectedId valid when a selected item is deleted; do not auto-select on initial entry
  useEffect(() => {
    if (selectedId === null) return
    if (!users.some((p) => p.id === selectedId)) {
      setSelectedId(null)
    }
  }, [users, selectedId])

  const activeUser = useMemo(() => users.find((p) => p.id === selectedId) || null, [users, selectedId])

  // Editable local copy for profile meta & base template
  const [editName, setEditName] = useState('')
  const [editShortID, setEditShortID] = useState('')
  const [editEnabled, setEditEnabled] = useState(true)
  const [editTemplate, setEditTemplate] = useState<UserBaseTemplate>({
    enable_mixed: true,
    mixed_port: 7890,
    allow_lan: false,
    enable_tun: false,
    enable_dns: true,
    default_target_type: 'direct',
    default_target_id: 0,
    group_order: [],
    extra_group_ids: [],
    extra_node_ids: [],
    node_nicknames: {},
    group_nicknames: {},
    custom_rules: [],
    raw_mihomo_override: '',
    raw_singbox_override: '',
  })
  const [customRulesText, setCustomRulesText] = useState('')

  useEffect(() => {
    if (activeUser) {
      if (skipNextSyncRef.current && prevUserIdRef.current === activeUser.id) {
        skipNextSyncRef.current = false
        return
      }
      prevUserIdRef.current = activeUser.id
      skipNextSyncRef.current = false
      setEditName(activeUser.name)
      setEditShortID(activeUser.short_id)
      setEditEnabled(activeUser.enabled)
      setEditTemplate({
        ...activeUser.base_template,
        enable_mixed: true,
        group_order: activeUser.base_template.group_order || [],
        extra_group_ids: activeUser.base_template.extra_group_ids || [],
        extra_node_ids: activeUser.base_template.extra_node_ids || [],
        node_nicknames: activeUser.base_template.node_nicknames || {},
        group_nicknames: activeUser.base_template.group_nicknames || {},
      })
      setCustomRulesText((activeUser.base_template.custom_rules || []).join('\n'))
    } else {
      prevUserIdRef.current = null
    }
  }, [activeUser])

  // Live Preview query
  const {
    data: previewData,
    isFetching: previewLoading,
    refetch: refetchPreview,
  } = useQuery({
    queryKey: ['user-preview', activeUser?.id, previewTarget],
    queryFn: () => api.get<CompileResult>(`/api/users/${activeUser!.id}/preview?target=${previewTarget}`),
    enabled: !!activeUser && detailTab === 'preview',
  })

  // Mutations
  const updateUserMutation = useMutation({
    mutationFn: (payload: any) => api.put<{ item: User }>(`/api/users/${activeUser!.id}`, payload),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['user-preview'] })
      toast('配置已保存', { type: 'success' })
    },
    onError: (e: any) => toast('保存失败', { type: 'error', description: e.message }),
  })

  const deleteUserMutation = useMutation({
    mutationFn: (id: number) => api.del(`/api/users/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      setSelectedId(null)
      toast('配置已删除', { type: 'success' })
    },
    onError: (e: any) => toast('删除失败', { type: 'error', description: e.message }),
  })

  const resetShortIdMutation = useMutation({
    mutationFn: (id: number) => api.post<{ short_id: string }>(`/api/users/${id}/reset-short-id`),
    onSuccess: (res) => {
      setEditShortID(res.short_id)
      qc.invalidateQueries({ queryKey: ['users'] })
      toast('标识已重置', { type: 'success', description: `/sub/${res.short_id}` })
    },
    onError: (e: any) => toast('重置标识失败', { type: 'error', description: e.message }),
  })

  const reorderListenersMutation = useMutation({
    mutationFn: ({ pid, ids }: { pid: number; ids: number[] }) =>
      api.put(`/api/users/${pid}/listeners/reorder`, { ids }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['user-preview'] })
    },
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['users'] })
      toast('端口监听排序保存失败', { type: 'error', description: e.message })
    },
  })

  const reorderUserGroupsMutation = useMutation({
    mutationFn: ({ pid, ids }: { pid: number; ids: number[] }) =>
      api.put<{ ok: boolean; item?: User }>(`/api/users/${pid}/groups/reorder`, { ids }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['user-preview'] })
    },
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['users'] })
      toast('分组排序保存失败', { type: 'error', description: e.message })
    },
  })

  const updateNodeNicknameMutation = useMutation({
    mutationFn: ({ pid, nid, nickname }: { pid: number; nid: number; nickname: string }) =>
      api.put<{ ok: boolean; node_nicknames: Record<string, string> }>(
        `/api/users/${pid}/nodes/${nid}/nickname`,
        { nickname },
      ),
    onSuccess: (res, vars) => {
      const nextNicknames = res.node_nicknames || {}
      skipNextSyncRef.current = true
      setEditTemplate((prev) => ({ ...prev, node_nicknames: nextNicknames }))
      qc.setQueryData(['users'], (old: { items: User[] } | undefined) => {
        if (!old) return old
        return {
          ...old,
          items: old.items.map((u) =>
            u.id === vars.pid
              ? { ...u, base_template: { ...u.base_template, node_nicknames: nextNicknames } }
              : u,
          ),
        }
      })
      qc.invalidateQueries({ queryKey: ['user-preview'] })
      setNicknameTargetNode(null)
      toast(vars.nickname.trim() ? '节点昵称已保存' : '节点昵称已清除', { type: 'success' })
    },
    onError: (e: any) => toast('保存昵称失败', { type: 'error', description: e.message }),
  })

  const updateGroupNicknameMutation = useMutation({
    mutationFn: ({ pid, gid, nickname }: { pid: number; gid: number; nickname: string }) =>
      api.put<{ ok: boolean; group_nicknames: Record<string, string> }>(
        `/api/users/${pid}/groups/${gid}/nickname`,
        { nickname },
      ),
    onSuccess: (res, vars) => {
      const nextNicknames = res.group_nicknames || {}
      skipNextSyncRef.current = true
      setEditTemplate((prev) => ({ ...prev, group_nicknames: nextNicknames }))
      qc.setQueryData(['users'], (old: { items: User[] } | undefined) => {
        if (!old) return old
        return {
          ...old,
          items: old.items.map((u) =>
            u.id === vars.pid
              ? { ...u, base_template: { ...u.base_template, group_nicknames: nextNicknames } }
              : u,
          ),
        }
      })
      qc.invalidateQueries({ queryKey: ['user-preview'] })
      setNicknameTargetGroup(null)
      toast(vars.nickname.trim() ? '分组昵称已保存' : '分组昵称已清除', { type: 'success' })
    },
    onError: (e: any) => toast('保存昵称失败', { type: 'error', description: e.message }),
  })

  const deleteListenerMutation = useMutation({
    mutationFn: ({ pid, lid }: { pid: number; lid: number }) => api.del(`/api/users/${pid}/listeners/${lid}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['user-preview'] })
      toast('端口监听已移除', { type: 'success' })
    },
    onError: (e: any) => toast('移除监听失败', { type: 'error', description: e.message }),
  })

  const reorderUsersMutation = useMutation({
    mutationFn: (ids: number[]) => api.put('/api/users/reorder', { ids }),
    onError: (e: any) => {
      qc.invalidateQueries({ queryKey: ['users'] })
      toast('排序保存失败', { type: 'error', description: e.message })
    },
  })

  const userDrag = useReorderableList({
    items: users,
    onReorder: (orderedIds, nextItems) => {
      qc.setQueryData(['users'], (old: { items: User[] } | undefined) =>
        old ? { ...old, items: nextItems } : { items: nextItems },
      )
      reorderUsersMutation.mutate(orderedIds)
    },
  })

  const isDirty = useMemo(() => {
    if (!activeUser) return false
    const savedRules = (activeUser.base_template.custom_rules || []).join('\n')
    return (
      editName !== activeUser.name ||
      editShortID !== activeUser.short_id ||
      editEnabled !== activeUser.enabled ||
      customRulesText !== savedRules ||
      JSON.stringify({
        ...editTemplate,
        group_order: editTemplate.group_order || [],
        extra_group_ids: editTemplate.extra_group_ids || [],
        extra_node_ids: editTemplate.extra_node_ids || [],
        node_nicknames: editTemplate.node_nicknames || {},
        group_nicknames: editTemplate.group_nicknames || {},
        custom_rules: [],
      }) !==
        JSON.stringify({
          ...activeUser.base_template,
          group_order: activeUser.base_template.group_order || [],
          extra_group_ids: activeUser.base_template.extra_group_ids || [],
          extra_node_ids: activeUser.base_template.extra_node_ids || [],
          node_nicknames: activeUser.base_template.node_nicknames || {},
          group_nicknames: activeUser.base_template.group_nicknames || {},
          custom_rules: [],
        })
    )
  }, [activeUser, editName, editShortID, editEnabled, editTemplate, customRulesText])

  // Compute groups & nodes associated via listeners + manually added extra groups/nodes
  const groupById = useMemo(() => new Map(groups.map((g) => [g.id, g])), [groups])
  const listenerGroupSources = useMemo(() => {
    const map = new Map<number, string[]>()
    if (!activeUser?.listeners) return map
    for (const l of activeUser.listeners) {
      if (l.target_type === 'group' && l.target_id > 0) {
        const arr = map.get(l.target_id) || []
        const label = `监听: ${l.name}`
        if (!arr.includes(label)) arr.push(label)
        map.set(l.target_id, arr)
      }
    }
    return map
  }, [activeUser])

  const extraGroupIdSet = useMemo(() => new Set(editTemplate.extra_group_ids || []), [editTemplate.extra_group_ids])

  const associatedGroups = useMemo(() => {
    const filtered = groups.filter((g) => listenerGroupSources.has(g.id) || extraGroupIdSet.has(g.id))
    const order = editTemplate.group_order || []
    if (order.length === 0) return filtered
    const rank = new Map<number, number>()
    order.forEach((id, idx) => {
      if (!rank.has(id)) rank.set(id, idx)
    })
    return [...filtered].sort((a, b) => {
      const ra = rank.get(a.id)
      const rb = rank.get(b.id)
      if (ra !== undefined && rb !== undefined) return ra - rb
      if (ra !== undefined) return -1
      if (rb !== undefined) return 1
      return 0
    })
  }, [groups, listenerGroupSources, extraGroupIdSet, editTemplate.group_order])

  const listenerDrag = useReorderableList({
    items: activeUser?.listeners || [],
    onReorder: (orderedIds, nextListeners) => {
      if (!activeUser) return
      qc.setQueryData(['users'], (old: { items: User[] } | undefined) => {
        if (!old) return old
        return {
          ...old,
          items: old.items.map((u) => (u.id === activeUser.id ? { ...u, listeners: nextListeners } : u)),
        }
      })
      reorderListenersMutation.mutate({ pid: activeUser.id, ids: orderedIds })
    },
  })

  const userGroupDrag = useReorderableList({
    items: associatedGroups,
    onReorder: (orderedIds) => {
      if (!activeUser) return
      setEditTemplate((prev) => ({ ...prev, group_order: orderedIds }))
      qc.setQueryData(['users'], (old: { items: User[] } | undefined) => {
        if (!old) return old
        return {
          ...old,
          items: old.items.map((u) =>
            u.id === activeUser.id
              ? { ...u, base_template: { ...u.base_template, group_order: orderedIds } }
              : u,
          ),
        }
      })
      reorderUserGroupsMutation.mutate({ pid: activeUser.id, ids: orderedIds })
    },
  })

  const listenerNodeSources = useMemo(() => {
    const map = new Map<number, string[]>()
    const addSrc = (nid: number, label: string) => {
      const arr = map.get(nid) || []
      if (!arr.includes(label)) arr.push(label)
      map.set(nid, arr)
    }
    if (activeUser?.listeners) {
      for (const l of activeUser.listeners) {
        if (l.target_type === 'node' && l.target_id > 0) {
          addSrc(l.target_id, `监听: ${l.name}`)
        } else if (l.target_type === 'group' && l.target_id > 0) {
          const g = groupById.get(l.target_id)
          for (const nid of g?.matched_node_ids || []) {
            addSrc(nid, `分组: ${g?.name || l.target_name || `#${l.target_id}`}`)
          }
        }
      }
    }
    for (const gid of editTemplate.extra_group_ids || []) {
      const g = groupById.get(gid)
      if (!g) continue
      for (const nid of g.matched_node_ids || []) {
        addSrc(nid, `分组: ${g.name}`)
      }
    }
    return map
  }, [activeUser, groupById, editTemplate.extra_group_ids])

  const extraNodeIdSet = useMemo(() => new Set(editTemplate.extra_node_ids || []), [editTemplate.extra_node_ids])

  const associatedNodes = useMemo(() => {
    return nodes
      .filter((n) => listenerNodeSources.has(n.id) || extraNodeIdSet.has(n.id))
      .sort((a, b) => {
        const aManual = !a.subscription_id
        const bManual = !b.subscription_id
        if (aManual !== bManual) return aManual ? -1 : 1
        const nickA = editTemplate.node_nicknames?.[String(a.id)]
        const nickB = editTemplate.node_nicknames?.[String(b.id)]
        const nameA = nickA || a.display_name || a.name
        const nameB = nickB || b.display_name || b.name
        return nameA.localeCompare(nameB, 'zh-CN')
      })
  }, [nodes, listenerNodeSources, extraNodeIdSet, editTemplate.node_nicknames])

  const handleSaveUserMeta = () => {
    if (!activeUser) return
    const rules = customRulesText
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean)
    updateUserMutation.mutate({
      name: editName,
      short_id: editShortID,
      enabled: editEnabled,
      dedup_enabled: true,
      tree_shake_enabled: true,
      base_template: { ...editTemplate, enable_mixed: true, custom_rules: rules },
    })
  }

  const qrUrl = qrUser
    ? getSubUrl(qrUser.short_id, publicBaseOverride, qrTarget === 'auto' ? undefined : qrTarget)
    : ''

  const handleCopy = async (label: string, text: string) => {
    await copyToClipboard(text)
    toast(`已复制 ${label}`, { type: 'success', description: text })
  }

  const handleDownloadPreview = () => {
    if (!previewData || !activeUser) return
    const ext = previewTarget === 'singbox' ? 'json' : previewTarget === 'uri' ? 'txt' : 'yaml'
    const blob = new Blob([previewData.content], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${activeUser.short_id}.${ext}`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div data-ui="用户页" className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
      {/* Left Sidebar: Full-height User List */}
      <Card data-ui="用户页/列表" className="lg:col-span-4 xl:col-span-3 lg:h-[calc(100vh-6.75rem)] lg:sticky lg:top-20 flex flex-col">
        <CardHeader data-ui="用户页/列表/头部" className="px-3.5 py-3 border-b border-border shrink-0">
          <div className="flex items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold">
              <Network className="h-4 w-4 text-blue-600 dark:text-blue-400" />
              列表
            </CardTitle>
            <Button
              data-ui="用户页/列表/新建按钮"
              size="sm"
              onClick={() => {
                setEditingUserMeta(null)
                setUserMetaOpen(true)
              }}
            >
              <Plus className="h-3.5 w-3.5" />
              新建
            </Button>
          </div>
        </CardHeader>
        <CardContent className="p-2 flex-1 overflow-y-auto space-y-1">
          {users.length === 0 ? (
            <div className="py-10 text-center text-xs text-muted-foreground">暂无数据</div>
          ) : (
            users.map((p) => (
              <div
                key={p.id}
                role="button"
                tabIndex={0}
                {...userDrag.getRowProps(p.id)}
                onClick={() => setSelectedId(p.id)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    setSelectedId(p.id)
                  }
                }}
                className={cn(
                  'w-full text-left rounded-lg px-2.5 py-2 transition-colors border cursor-pointer',
                  selectedId === p.id
                    ? 'bg-blue-600/10 border-blue-500/40 dark:bg-blue-500/15'
                    : 'border-transparent hover:bg-muted/60',
                  userDrag.draggingId === p.id && 'opacity-50',
                  userDrag.dragOverId === p.id && userDrag.draggingId !== null && userDrag.draggingId !== p.id && 'ring-2 ring-blue-500/50',
                )}
              >
                <div className="flex items-center justify-between gap-1.5">
                  <button
                    type="button"
                    title="拖拽排序"
                    aria-label={`拖拽排序 ${p.name}`}
                    {...userDrag.getHandleProps(p.id)}
                    className="p-0.5 rounded text-muted-foreground/70 hover:text-foreground hover:bg-muted cursor-grab active:cursor-grabbing shrink-0"
                  >
                    <GripVertical className="h-3.5 w-3.5" />
                  </button>
                  <span className="font-medium text-sm truncate flex-1 min-w-0">{p.name}</span>
                  <div className="flex items-center gap-0.5 shrink-0">
                    <Badge variant={p.enabled ? 'emerald' : 'slate'} className="font-mono text-[10px] mr-1">
                      {p.listener_count} 端口
                    </Badge>
                    <button
                      type="button"
                      title="二维码"
                      aria-label={`查看 ${p.name} 二维码`}
                      onClick={(e) => {
                        e.stopPropagation()
                        setQrTarget('auto')
                        setQrUser(p)
                      }}
                      className="p-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
                    >
                      <QrCode className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      title="编辑"
                      aria-label={`编辑 ${p.name}`}
                      onClick={(e) => {
                        e.stopPropagation()
                        setEditingUserMeta(p)
                        setUserMetaOpen(true)
                      }}
                      className="p-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted transition-colors"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      title="删除"
                      aria-label={`删除 ${p.name}`}
                      onClick={(e) => {
                        e.stopPropagation()
                        if (window.confirm(`确认删除配置「${p.name}」？`)) {
                          deleteUserMutation.mutate(p.id)
                        }
                      }}
                      className="p-1 rounded text-muted-foreground hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
                <div className="flex items-center justify-between mt-0.5 text-[11px]">
                  <span className="font-mono text-blue-600 dark:text-blue-400">/sub/{p.short_id}</span>
                  {!p.enabled && <span className="text-[10px] text-muted-foreground">已停用</span>}
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      {/* Right Workbench */}
      <div data-ui="用户页/属性区" className="lg:col-span-8 xl:col-span-9 space-y-4">
        {!activeUser ? null : (
          <>
            {/* Top Switches & Save Card */}
            <Card data-ui="用户页/属性/顶部栏" className="border-blue-500/25">
              <CardContent className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-5 text-xs">
                  <label className="flex items-center gap-1.5 cursor-pointer font-semibold">
                    启用 <Switch checked={editEnabled} onCheckedChange={setEditEnabled} />
                  </label>
                </div>
                <Button
                  data-ui="用户页/属性/保存按钮"
                  size="sm"
                  variant={isDirty ? 'emerald' : 'default'}
                  onClick={handleSaveUserMeta}
                  disabled={updateUserMutation.isPending}
                >
                  <Save className="h-3.5 w-3.5" />
                  {isDirty ? '保存更改' : '保存'}
                </Button>
              </CardContent>
            </Card>

            {/* 5-Tab Detail Workbench */}
            <Tabs value={detailTab} onValueChange={setDetailTab}>
              <TabsList data-ui="用户页/属性/标签栏">
                <TabsTrigger value="template" className="gap-1.5">
                  <SlidersHorizontal className="h-3.5 w-3.5" />
                  基础配置
                </TabsTrigger>
                <TabsTrigger value="listeners" className="gap-1.5">
                  <Network className="h-3.5 w-3.5" />
                  端口监听
                </TabsTrigger>
                <TabsTrigger value="groups" className="gap-1.5">
                  <Layers className="h-3.5 w-3.5" />
                  分组
                </TabsTrigger>
                <TabsTrigger value="nodes" className="gap-1.5">
                  <Server className="h-3.5 w-3.5" />
                  节点
                </TabsTrigger>
                <TabsTrigger value="preview" className="gap-1.5">
                  <Code2 className="h-3.5 w-3.5" />
                  预览
                </TabsTrigger>
              </TabsList>

              {/* Tab 1: Multi-SOCKS Listeners */}
              <TabsContent value="listeners" data-ui="用户页/端口监听" className="space-y-4">
                <Card>
                  <CardHeader className="flex flex-row flex-wrap items-center justify-start gap-2 pb-3">
                    <Button
                      data-ui="用户页/端口监听/添加按钮"
                      size="sm"
                      onClick={() => {
                        setEditingListener(null)
                        setListenerDialogOpen(true)
                      }}
                    >
                      <Plus className="h-3.5 w-3.5" />
                      添加
                    </Button>
                  </CardHeader>
                  <CardContent className="p-0">
                    <div className="overflow-x-auto">
                      <table data-ui="用户页/端口监听/表格" className="w-full text-sm">
                        <thead>
                          <tr className="border-y border-border bg-muted/40 text-xs text-muted-foreground text-left">
                            <th className="w-8 px-2 py-2.5">
                              <span className="sr-only">排序</span>
                            </th>
                            <th className="px-4 py-2.5 font-medium">操作</th>
                            <th className="px-4 py-2.5 font-medium">名称</th>
                            <th className="px-4 py-2.5 font-medium">协议</th>
                            <th className="px-4 py-2.5 font-medium">监听</th>
                            <th className="px-4 py-2.5 font-medium">鉴权</th>
                            <th className="px-4 py-2.5 font-medium">路由出口</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-border/60">
                          {!activeUser.listeners || activeUser.listeners.length === 0 ? (
                            <tr>
                              <td colSpan={7} className="py-12 text-center text-muted-foreground text-sm">
                                暂无数据
                              </td>
                            </tr>
                          ) : (
                            activeUser.listeners.map((l) => (
                              <tr
                                key={l.id}
                                {...listenerDrag.getRowProps(l.id)}
                                className={cn(
                                  'hover:bg-muted/40 transition-colors',
                                  listenerDrag.draggingId === l.id && 'opacity-50',
                                  listenerDrag.dragOverId === l.id &&
                                    listenerDrag.draggingId !== null &&
                                    listenerDrag.draggingId !== l.id &&
                                    'bg-blue-500/10',
                                )}
                              >
                                <td className="px-2 py-2.5">
                                  <button
                                    type="button"
                                    title="拖拽排序"
                                    aria-label={`拖拽排序 ${l.name}`}
                                    {...listenerDrag.getHandleProps(l.id)}
                                    className="p-0.5 rounded text-muted-foreground/70 hover:text-foreground hover:bg-muted cursor-grab active:cursor-grabbing"
                                  >
                                    <GripVertical className="h-3.5 w-3.5" />
                                  </button>
                                </td>
                                <td className="px-4 py-2.5">
                                  <div className="inline-flex items-center gap-1">
                                    <Button
                                      size="icon"
                                      variant="ghost"
                                      onClick={() => {
                                        setEditingListener(l)
                                        setListenerDialogOpen(true)
                                      }}
                                    >
                                      <Pencil className="h-3.5 w-3.5" />
                                    </Button>
                                    <Button
                                      size="icon"
                                      variant="ghost"
                                      onClick={() => deleteListenerMutation.mutate({ pid: activeUser.id, lid: l.id })}
                                    >
                                      <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                                    </Button>
                                  </div>
                                </td>
                                <td className="px-4 py-2.5 font-mono text-xs font-medium">{l.name}</td>
                                <td className="px-4 py-2.5">
                                  <Badge variant="default" className="font-mono uppercase">
                                    {l.protocol}
                                  </Badge>
                                </td>
                                <td className="px-4 py-2.5 font-mono tabular-nums text-xs font-semibold">
                                  {l.listen_addr ? `${l.listen_addr}:${l.port}` : `:${l.port}`}
                                </td>
                                <td className="px-4 py-2.5 text-xs whitespace-nowrap">
                                  {l.protocol === 'vless' ? (
                                    <span className="inline-flex items-center gap-1.5 font-mono text-muted-foreground" title={l.config?.uuid || ''}>
                                      {l.config?.tls_enabled ? <Lock className="h-3 w-3 text-emerald-500" /> : <Unlock className="h-3 w-3" />}
                                      <span>{(l.config?.uuid || '').slice(0, 8) || '-'}</span>
                                      {l.config?.transport_type === 'ws' && <Badge variant="slate" className="px-1.5 py-0 text-[10px]">WS</Badge>}
                                      {l.config?.tls_enabled && <Badge variant="emerald" className="px-1.5 py-0 text-[10px]">TLS</Badge>}
                                    </span>
                                  ) : l.protocol === 'hysteria2' ? (
                                    <span className="inline-flex items-center gap-1.5 font-mono text-muted-foreground">
                                      <Lock className="h-3 w-3 text-emerald-500" />
                                      <span>{l.password || '-'}</span>
                                      {l.config?.obfs_password && <Badge variant="slate" className="px-1.5 py-0 text-[10px]">OBFS</Badge>}
                                      <Badge variant="emerald" className="px-1.5 py-0 text-[10px]">H3</Badge>
                                    </span>
                                  ) : l.username || l.password ? (
                                    <span className="inline-flex items-center gap-1 font-mono text-muted-foreground">
                                      <Lock className="h-3 w-3 text-emerald-500" />
                                      {l.username}:{l.password}
                                    </span>
                                  ) : (
                                    <span className="inline-flex items-center gap-1 text-muted-foreground">
                                      <Unlock className="h-3 w-3" />
                                      无鉴权
                                    </span>
                                  )}
                                </td>
                                <td className="px-4 py-2.5">
                                  <div className="inline-flex items-center gap-1.5">
                                    <ArrowRight className="h-3.5 w-3.5 text-emerald-500" />
                                    <Badge variant={l.target_type === 'group' ? 'emerald' : 'slate'}>
                                      {l.target_type === 'group' ? '组' : l.target_type === 'node' ? '节点' : l.target_type.toUpperCase()}
                                      {' · '}
                                      {l.target_name || `#${l.target_id}`}
                                    </Badge>
                                  </div>
                                </td>
                              </tr>
                            ))
                          )}
                        </tbody>
                      </table>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              {/* Tab 2: Base Template & Raw Overrides */}
              <TabsContent value="template" data-ui="用户页/基础配置">
                <Card>
                  <CardContent className="p-3 divide-y divide-border/60 text-xs">
                    {/* Block 1: 基础 */}
                    <div data-ui="用户页/基础配置/基础" className="pb-2 space-y-1.5">
                      <div className="text-xs font-semibold text-foreground leading-none">基础</div>
                      {/* 端口 & 允许局域网（默认端口始终开启） */}
                      <div className="flex flex-wrap items-center gap-6 py-0.5">
                        <div className="flex items-center gap-2">
                          <label className="font-medium text-muted-foreground shrink-0">端口</label>
                          <Input
                            type="number"
                            className="h-7 w-28 font-mono tabular-nums text-xs"
                            value={editTemplate.mixed_port}
                            onChange={(e) => setEditTemplate({ ...editTemplate, mixed_port: Number(e.target.value) })}
                          />
                        </div>
                        <div className="flex items-center gap-2">
                          <span className="inline-flex items-center gap-1 font-medium text-muted-foreground">
                            允许局域网
                            <span className="relative group inline-flex items-center">
                              <HelpCircle className="h-3.5 w-3.5 text-muted-foreground cursor-help" />
                              <span className="pointer-events-none opacity-0 group-hover:opacity-100 transition-opacity duration-100 absolute left-1/2 -translate-x-1/2 bottom-full mb-1.5 px-2 py-1 rounded bg-popover text-popover-foreground border border-border shadow-md text-[11px] whitespace-nowrap z-50">
                                Allow LAN
                              </span>
                            </span>
                          </span>
                          <Switch
                            checked={editTemplate.allow_lan}
                            onCheckedChange={(v) => setEditTemplate({ ...editTemplate, allow_lan: v })}
                          />
                        </div>
                      </div>

                      {/* Row 3: 内置轻量 DNS & TUN 模式 */}
                      <div className="flex flex-wrap items-center gap-6 py-0.5">
                        <label className="flex items-center gap-2 cursor-pointer">
                          <span className="font-medium">内置轻量 DNS</span>
                          <Switch
                            checked={editTemplate.enable_dns}
                            onCheckedChange={(v) => setEditTemplate({ ...editTemplate, enable_dns: v })}
                          />
                        </label>
                        <label className="flex items-center gap-2 cursor-pointer">
                          <span className="font-medium">TUN 模式</span>
                          <Switch
                            checked={editTemplate.enable_tun}
                            onCheckedChange={(v) => setEditTemplate({ ...editTemplate, enable_tun: v })}
                          />
                        </label>
                      </div>
                    </div>

                    {/* Block 2: 分流 */}
                    <div data-ui="用户页/基础配置/分流" className="py-2 space-y-1.5">
                      <div className="flex flex-wrap items-center gap-1.5 leading-none">
                        <span className="text-xs font-semibold text-foreground">分流</span>
                        <div className="relative inline-flex items-center">
                          <button
                            type="button"
                            onClick={() => setRuleHelpOpen((v) => !v)}
                            className="inline-flex items-center justify-center text-muted-foreground hover:text-foreground transition-colors"
                            title="查看分流规则说明"
                          >
                            <HelpCircle className="h-3.5 w-3.5" />
                          </button>
                          {ruleHelpOpen && (
                            <div className="absolute left-0 top-full mt-1.5 w-80 sm:w-96 rounded-lg border border-border bg-popover p-3 text-xs text-popover-foreground shadow-lg z-50 space-y-1.5 leading-normal">
                              <div className="font-semibold">常见分流规则语法示例：</div>
                              <ul className="space-y-1 font-mono text-[11px] text-muted-foreground">
                                <li>• 域名后缀：DOMAIN-SUFFIX,google.com,代理组</li>
                                <li>• 域名关键字：DOMAIN-KEYWORD,openai,代理组</li>
                                <li>• IP 段：IP-CIDR,192.168.0.0/16,DIRECT</li>
                                <li>• GeoIP：GEOIP,CN,DIRECT</li>
                                <li>• 应用进程：PROCESS-NAME,Telegram.exe,代理组</li>
                              </ul>
                              <div className="pt-1 border-t border-border/60 flex items-center justify-between">
                                <span className="text-muted-foreground">更多规则语法请参考官方文档</span>
                                <a
                                  href="https://wiki.metacubex.one/config/rules/"
                                  target="_blank"
                                  rel="noreferrer"
                                  className="inline-flex items-center gap-1 text-blue-600 dark:text-blue-400 hover:underline font-medium"
                                >
                                  完整规则文档
                                  <ExternalLink className="h-3 w-3" />
                                </a>
                              </div>
                            </div>
                          )}
                        </div>
                        <span className="text-[11px] text-muted-foreground leading-none">
                          每行一条规则，Clash 语法，Sing-box 自动转换常见规则
                        </span>
                      </div>

                      <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
                        <div className="flex items-center gap-2">
                          <label className="text-xs font-medium text-muted-foreground shrink-0">默认兜底出口</label>
                          <SelectNative
                            className="h-7 text-xs"
                            value={editTemplate.default_target_type}
                            onChange={(e) =>
                              setEditTemplate({ ...editTemplate, default_target_type: e.target.value as any, default_target_id: 0 })
                            }
                          >
                            <option value="direct">直连 (DIRECT)</option>
                            <option value="reject">拒绝 (REJECT)</option>
                            <option value="group">指定分组</option>
                            <option value="node">指定单节点</option>
                          </SelectNative>
                        </div>
                        {editTemplate.default_target_type === 'group' && (
                          <div className="flex items-center gap-2">
                            <label className="text-xs font-medium text-muted-foreground shrink-0">目标分组</label>
                            <SelectNative
                              className="h-7 text-xs"
                              value={String(editTemplate.default_target_id || '')}
                              onChange={(e) => setEditTemplate({ ...editTemplate, default_target_id: Number(e.target.value) })}
                            >
                              <option value="0">请选择...</option>
                              {groups.map((g) => (
                                <option key={g.id} value={g.id}>
                                  {g.name}
                                </option>
                              ))}
                            </SelectNative>
                          </div>
                        )}
                        {editTemplate.default_target_type === 'node' && (
                          <div className="flex items-center gap-2">
                            <label className="text-xs font-medium text-muted-foreground shrink-0">目标节点</label>
                            <SelectNative
                              className="h-7 text-xs"
                              value={String(editTemplate.default_target_id || '')}
                              onChange={(e) => setEditTemplate({ ...editTemplate, default_target_id: Number(e.target.value) })}
                            >
                              <option value="0">请选择...</option>
                              {nodes.map((n) => (
                                <option key={n.id} value={n.id}>
                                  {n.display_name || n.name}
                                </option>
                              ))}
                            </SelectNative>
                          </div>
                        )}
                      </div>
                      <Textarea
                        className="font-mono text-xs min-h-[72px]"
                        value={customRulesText}
                        onChange={(e) => setCustomRulesText(e.target.value)}
                        placeholder={'DOMAIN-SUFFIX,cn,DIRECT\nIP-CIDR,192.168.0.0/16,DIRECT'}
                      />
                    </div>

                    {/* Block 3: 高级覆写 */}
                    <div data-ui="用户页/基础配置/高级覆写" className="pt-2 space-y-1.5">
                      <div className="text-xs font-semibold text-foreground leading-none">高级覆写</div>
                      <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
                        <div className="space-y-1">
                          <label className="text-xs font-medium text-muted-foreground">Mihomo Raw YAML 深度合并覆写（可选）</label>
                          <Textarea
                            className="font-mono text-xs min-h-[88px]"
                            value={editTemplate.raw_mihomo_override || ''}
                            onChange={(e) => setEditTemplate({ ...editTemplate, raw_mihomo_override: e.target.value })}
                            placeholder={'external-controller: 127.0.0.1:9090\nipv6: false'}
                          />
                        </div>
                        <div className="space-y-1">
                          <label className="text-xs font-medium text-muted-foreground">Sing-box Raw JSON 深度合并覆写（可选）</label>
                          <Textarea
                            className="font-mono text-xs min-h-[88px]"
                            value={editTemplate.raw_singbox_override || ''}
                            onChange={(e) => setEditTemplate({ ...editTemplate, raw_singbox_override: e.target.value })}
                            placeholder={'{\n  "experimental": {\n    "clash_api": { "external_controller": "127.0.0.1:9090" }\n  }\n}'}
                          />
                        </div>
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              {/* Tab 3: Associated & Manual Extra Groups */}
              <TabsContent value="groups" data-ui="用户页/分组" className="space-y-4">
                <Card>
                  <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
                    <div className="flex items-center gap-2">
                      <Button
                        data-ui="用户页/分组/添加按钮"
                        size="sm"
                        onClick={() => setExtraGroupsDialogOpen(true)}
                      >
                        <Plus className="h-3.5 w-3.5" />
                        添加分组
                      </Button>
                      <span className="text-xs text-muted-foreground">
                        共 {associatedGroups.length} 个关联分组（含端口监听路由及手动追加，变更后请点击右上角「保存更改」）
                      </span>
                    </div>
                  </CardHeader>
                  <CardContent className="p-0">
                    <div className="overflow-x-auto">
                      <table data-ui="用户页/分组/表格" className="w-full text-sm">
                        <thead>
                          <tr className="border-y border-border bg-muted/40 text-xs text-muted-foreground text-left">
                            <th className="w-8 px-2 py-2.5">
                              <span className="sr-only">排序</span>
                            </th>
                            <th className="px-4 py-2.5 font-medium">操作</th>
                            <th className="px-4 py-2.5 font-medium">名称</th>
                            <th className="px-4 py-2.5 font-medium">策略</th>
                            <th className="px-4 py-2.5 font-medium">匹配节点</th>
                            <th className="px-4 py-2.5 font-medium">来源</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-border/60">
                          {associatedGroups.length === 0 ? (
                            <tr>
                              <td colSpan={6} className="py-12 text-center text-muted-foreground text-sm">
                                暂无数据
                              </td>
                            </tr>
                          ) : (
                            associatedGroups.map((g) => {
                              const srcs = listenerGroupSources.get(g.id) || []
                              const isManual = extraGroupIdSet.has(g.id)
                              const groupNickname = editTemplate.group_nicknames?.[String(g.id)] || ''
                              return (
                                <tr
                                  key={g.id}
                                  {...userGroupDrag.getRowProps(g.id)}
                                  className={cn(
                                    'hover:bg-muted/40 transition-colors',
                                    userGroupDrag.draggingId === g.id && 'opacity-50',
                                    userGroupDrag.dragOverId === g.id &&
                                      userGroupDrag.draggingId !== null &&
                                      userGroupDrag.draggingId !== g.id &&
                                      'bg-blue-500/10',
                                  )}
                                >
                                  <td className="px-2 py-2.5">
                                    <button
                                      type="button"
                                      title="拖拽排序"
                                      aria-label={`拖拽排序 ${g.name}`}
                                      {...userGroupDrag.getHandleProps(g.id)}
                                      className="p-0.5 rounded text-muted-foreground/70 hover:text-foreground hover:bg-muted cursor-grab active:cursor-grabbing"
                                    >
                                      <GripVertical className="h-3.5 w-3.5" />
                                    </button>
                                  </td>
                                  <td className="px-4 py-2.5">
                                    <div className="flex items-center gap-1">
                                      <Button
                                        size="icon"
                                        variant="ghost"
                                        title="设置昵称"
                                        onClick={() => setNicknameTargetGroup(g)}
                                      >
                                        <Pencil className="h-3.5 w-3.5" />
                                      </Button>
                                      {isManual && srcs.length === 0 && (
                                        <Button
                                          size="icon"
                                          variant="ghost"
                                          title="移除手动添加"
                                          onClick={() =>
                                            setEditTemplate({
                                              ...editTemplate,
                                              extra_group_ids: (editTemplate.extra_group_ids || []).filter((id) => id !== g.id),
                                            })
                                          }
                                        >
                                          <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                                        </Button>
                                      )}
                                    </div>
                                  </td>
                                  <td className="px-4 py-2.5 text-xs">
                                    {groupNickname ? (
                                      <div className="flex items-center gap-1.5 min-w-0">
                                        <span className="font-medium truncate">{groupNickname}</span>
                                        <span className="text-[11px] text-muted-foreground truncate">({g.name})</span>
                                      </div>
                                    ) : (
                                      <span className="font-medium">{g.name}</span>
                                    )}
                                  </td>
                                  <td className="px-4 py-2.5">
                                    <Badge variant="default" className="font-mono text-[10px]">
                                      {g.strategy}
                                    </Badge>
                                  </td>
                                  <td className="px-4 py-2.5 font-mono tabular-nums text-xs text-muted-foreground">
                                    {g.matched_node_count}
                                  </td>
                                  <td className="px-4 py-2.5">
                                    <div className="flex flex-wrap items-center gap-1">
                                      {srcs.map((s) => (
                                        <Badge key={s} variant="slate" className="text-[10px]">
                                          {s}
                                        </Badge>
                                      ))}
                                      {isManual && (
                                        <Badge variant="emerald" className="text-[10px]">
                                          手动添加
                                        </Badge>
                                      )}
                                    </div>
                                  </td>
                                </tr>
                              )
                            })
                          )}
                        </tbody>
                      </table>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              {/* Tab 4: Associated & Manual Extra Nodes */}
              <TabsContent value="nodes" data-ui="用户页/节点" className="space-y-4">
                <Card>
                  <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
                    <div className="flex items-center gap-2">
                      <Button
                        data-ui="用户页/节点/添加按钮"
                        size="sm"
                        onClick={() => setExtraNodesDialogOpen(true)}
                      >
                        <Plus className="h-3.5 w-3.5" />
                        添加节点
                      </Button>
                      <span className="text-xs text-muted-foreground">
                        共 {associatedNodes.length} 个关联节点（含端口监听路由及手动追加，变更后请点击右上角「保存更改」）
                      </span>
                    </div>
                  </CardHeader>
                  <CardContent className="p-0">
                    <div className="overflow-x-auto">
                      <table data-ui="用户页/节点/表格" className="w-full text-sm">
                        <thead>
                          <tr className="border-y border-border bg-muted/40 text-xs text-muted-foreground text-left">
                            <th className="px-4 py-2.5 font-medium">操作</th>
                            <th className="px-4 py-2.5 font-medium">名称</th>
                            <th className="px-4 py-2.5 font-medium">协议</th>
                            <th className="px-4 py-2.5 font-medium">地址</th>
                            <th className="px-4 py-2.5 font-medium">来源</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-border/60">
                          {associatedNodes.length === 0 ? (
                            <tr>
                              <td colSpan={5} className="py-12 text-center text-muted-foreground text-sm">
                                暂无数据
                              </td>
                            </tr>
                          ) : (
                            associatedNodes.map((n) => {
                              const srcs = listenerNodeSources.get(n.id) || []
                              const isManual = extraNodeIdSet.has(n.id)
                              const origName = n.display_name || n.name
                              const nickname = editTemplate.node_nicknames?.[String(n.id)] || ''
                              return (
                                <tr key={n.id} className="hover:bg-muted/40">
                                  <td className="px-4 py-2.5">
                                    <div className="flex items-center gap-1">
                                      <Button
                                        size="icon"
                                        variant="ghost"
                                        title="设置昵称"
                                        onClick={() => setNicknameTargetNode(n)}
                                      >
                                        <Pencil className="h-3.5 w-3.5" />
                                      </Button>
                                      {isManual && (
                                        <Button
                                          size="icon"
                                          variant="ghost"
                                          title="移除手动添加"
                                          onClick={() =>
                                            setEditTemplate({
                                              ...editTemplate,
                                              extra_node_ids: (editTemplate.extra_node_ids || []).filter((id) => id !== n.id),
                                            })
                                          }
                                        >
                                          <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                                        </Button>
                                      )}
                                    </div>
                                  </td>
                                  <td className="px-4 py-2.5 text-xs">
                                    {nickname ? (
                                      <div className="flex items-center gap-1.5 min-w-0">
                                        <span className="font-medium truncate">{nickname}</span>
                                        <span className="text-[11px] text-muted-foreground truncate">({origName})</span>
                                      </div>
                                    ) : (
                                      <span className="font-medium">{origName}</span>
                                    )}
                                  </td>
                                  <td className="px-4 py-2.5">
                                    <Badge variant="default" className="font-mono uppercase text-[10px]">
                                      {n.protocol}
                                    </Badge>
                                  </td>
                                  <td className="px-4 py-2.5 font-mono tabular-nums text-xs text-muted-foreground">
                                    {n.server}:{n.port}
                                  </td>
                                  <td className="px-4 py-2.5">
                                    <div className="flex flex-wrap items-center gap-1">
                                      {srcs.map((s) => (
                                        <Badge key={s} variant="slate" className="text-[10px]">
                                          {s}
                                        </Badge>
                                      ))}
                                      {isManual && (
                                        <Badge variant="emerald" className="text-[10px]">
                                          手动添加
                                        </Badge>
                                      )}
                                    </div>
                                  </td>
                                </tr>
                              )
                            })
                          )}
                        </tbody>
                      </table>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              {/* Tab 4: Live Config Preview */}
              <TabsContent value="preview" data-ui="用户页/预览">
                <Card className="flex flex-col h-[calc(100vh-14.5rem)] min-h-[360px] overflow-hidden">
                  <CardHeader className="h-10 px-3 py-0 space-y-0 flex flex-row flex-wrap items-center justify-between gap-2 border-b border-border/60 shrink-0">
                    <div className="flex items-center gap-2">
                      <div className="inline-flex rounded-lg bg-muted p-1">
                        <button
                          type="button"
                          onClick={() => setPreviewTarget('mihomo')}
                          className={cn(
                            'px-3 py-1 rounded-md text-xs font-medium transition-colors',
                            previewTarget === 'mihomo' ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground',
                          )}
                        >
                          Mihomo YAML
                        </button>
                        <button
                          type="button"
                          onClick={() => setPreviewTarget('singbox')}
                          className={cn(
                            'px-3 py-1 rounded-md text-xs font-medium transition-colors',
                            previewTarget === 'singbox' ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground',
                          )}
                        >
                          Sing-box JSON
                        </button>
                        <button
                          type="button"
                          onClick={() => setPreviewTarget('uri')}
                          className={cn(
                            'px-3 py-1 rounded-md text-xs font-medium transition-colors',
                            previewTarget === 'uri' ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground',
                          )}
                        >
                          V2Ray / 小火箭
                        </button>
                      </div>
                      {previewData && (
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Badge variant="slate" className="font-mono tabular-nums">
                            {previewData.listener_count} 监听
                          </Badge>
                          <Badge variant="emerald" className="font-mono tabular-nums">
                            {previewData.node_count} 节点
                          </Badge>
                          <Badge variant="default" className="font-mono tabular-nums">
                            {previewData.group_count} 组
                          </Badge>
                          {previewData.dedup_removed_count > 0 && (
                            <Badge variant="amber" className="font-mono tabular-nums">
                              已去重 {previewData.dedup_removed_count}
                            </Badge>
                          )}
                        </div>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <Button size="sm" variant="outline" onClick={() => refetchPreview()} disabled={previewLoading}>
                        <RefreshCw className={`h-3.5 w-3.5 ${previewLoading ? 'animate-spin' : ''}`} />
                        刷新
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!previewData}
                        onClick={() => handleCopy('配置内容', previewData!.content)}
                      >
                        <Copy className="h-3.5 w-3.5" />
                        复制代码
                      </Button>
                      <Button size="sm" disabled={!previewData} onClick={handleDownloadPreview}>
                        <Download className="h-3.5 w-3.5" />
                        下载文件
                      </Button>
                    </div>
                  </CardHeader>
                  <CardContent className="p-3 flex-1 min-h-0 flex flex-col gap-2 overflow-hidden">
                    {previewData?.warnings && previewData.warnings.length > 0 && (
                      <div className="shrink-0 rounded-lg border border-amber-500/40 bg-amber-50/70 dark:bg-amber-950/30 p-2.5 space-y-1">
                        {previewData.warnings.map((w, i) => (
                          <div key={i} className="flex items-start gap-2 text-xs text-amber-800 dark:text-amber-300">
                            <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" />
                            <span>{w}</span>
                          </div>
                        ))}
                      </div>
                    )}

                    <div className="flex-1 min-h-0 rounded-lg border border-slate-800 bg-slate-950 text-slate-100 p-3 overflow-auto">
                      <pre className="font-mono text-xs leading-relaxed whitespace-pre">
                        {previewLoading && !previewData ? '编译预览中...' : previewData?.content || ''}
                      </pre>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>
            </Tabs>
          </>
        )}
      </div>

      {/* Create / Edit User Meta Dialog */}
      <UserMetaDialog
        open={userMetaOpen}
        onOpenChange={(o) => {
          setUserMetaOpen(o)
          if (!o) setEditingUserMeta(null)
        }}
        editingUser={editingUserMeta}
        onSaved={(p, isCreate) => {
          qc.invalidateQueries({ queryKey: ['users'] })
          qc.invalidateQueries({ queryKey: ['user-preview'] })
          if (isCreate) {
            setSelectedId(p.id)
          }
        }}
      />

      {/* QR Code Dialog */}
      <Dialog open={!!qrUser} onOpenChange={(o) => !o && setQrUser(null)}>
        <DialogContent data-ui="用户页/订阅二维码弹窗" className="max-w-md text-center">
          <DialogHeader>
            <DialogTitle>{qrUser?.name || '扫码导入订阅'}</DialogTitle>
            <DialogDescription>默认按客户端 User-Agent 自适应返回，也可显式指定内核参数</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col items-center gap-3 py-2">
            {/* Target selector */}
            <div className="inline-flex max-w-full items-stretch overflow-x-auto rounded-lg border border-border bg-muted/40 p-1 text-xs">
              {(
                [
                  { id: 'auto', label: '默认' },
                  { id: 'mihomo', label: 'Mihomo', param: '(?t=m)' },
                  { id: 'singbox', label: 'Sing-box', param: '(?t=s)' },
                  { id: 'v2ray', label: 'V2Ray / 小火箭', param: '(?t=v)' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setQrTarget(opt.id)}
                  className={cn(
                    'flex shrink-0 flex-col items-center justify-center gap-0.5 whitespace-nowrap px-3 py-1.5 rounded-md font-medium leading-tight transition-colors',
                    qrTarget === opt.id
                      ? 'bg-background text-foreground shadow-sm'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <span>{opt.label}</span>
                  {'param' in opt && opt.param && (
                    <span className="font-mono tabular-nums text-[11px] font-normal opacity-75">
                      {opt.param}
                    </span>
                  )}
                </button>
              ))}
            </div>

            {/* URL text + copy button */}
            <div className="w-full flex items-center gap-2 rounded-md border border-border bg-muted/40 px-2.5 py-1.5">
              <code className="flex-1 text-xs font-mono text-left truncate select-all" title={qrUrl}>
                {qrUrl}
              </code>
              <Button size="sm" variant="outline" className="h-7 px-2 shrink-0" onClick={() => handleCopy('订阅链接', qrUrl)}>
                <Copy className="h-3.5 w-3.5" />
                复制
              </Button>
            </div>

            {/* QR Code */}
            <div className="rounded-xl bg-white p-4 shadow-sm border border-slate-200">
              <QRCodeSVG value={qrUrl || 'https://example.com'} size={200} />
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* Single Listener Create/Edit Dialog */}
      {activeUser && (
        <ListenerFormDialog
          open={listenerDialogOpen}
          onOpenChange={setListenerDialogOpen}
          profileId={activeUser.id}
          defaultListenAddr={defaultListenAddr}
          existingListeners={activeUser.listeners || []}
          editing={editingListener}
          groups={groups}
          nodes={nodes}
          onSaved={() => {
            qc.invalidateQueries({ queryKey: ['users'] })
            qc.invalidateQueries({ queryKey: ['user-preview'] })
          }}
        />
      )}

      {/* Extra Manual Groups & Nodes Picker Dialogs */}
      {activeUser && (
        <>
          <ExtraPickerDialog
            dataUi="用户页/分组/添加分组弹窗"
            title="添加额外分组"
            searchPlaceholder="搜索分组名称或策略..."
            emptyText="暂无匹配分组"
            selectedUnit="个额外分组"
            open={extraGroupsDialogOpen}
            onOpenChange={setExtraGroupsDialogOpen}
            items={groups}
            selectedIds={editTemplate.extra_group_ids || []}
            filterItem={(g, q) => g.name.toLowerCase().includes(q) || g.strategy.toLowerCase().includes(q)}
            renderPrimary={(g) => g.name}
            renderSecondary={(g) => `${g.strategy} · ${g.matched_node_count} 节点`}
            onConfirm={(ids) => setEditTemplate({ ...editTemplate, extra_group_ids: ids })}
          />
          <ExtraPickerDialog
            dataUi="用户页/节点/添加节点弹窗"
            title="添加额外节点"
            searchPlaceholder="搜索节点名称、地址或协议..."
            emptyText="暂无匹配节点"
            selectedUnit="个额外节点"
            open={extraNodesDialogOpen}
            onOpenChange={setExtraNodesDialogOpen}
            items={nodes}
            selectedIds={editTemplate.extra_node_ids || []}
            filterItem={(n, q) =>
              (n.display_name || n.name).toLowerCase().includes(q) ||
              n.name.toLowerCase().includes(q) ||
              n.server.toLowerCase().includes(q) ||
              n.protocol.toLowerCase().includes(q)
            }
            renderPrimary={(n) => n.display_name || n.name}
            renderSecondary={(n) => `${n.protocol.toUpperCase()} · ${n.server}:${n.port}`}
            onConfirm={(ids) => setEditTemplate({ ...editTemplate, extra_node_ids: ids })}
          />
          <NicknameDialog
            open={!!nicknameTargetNode}
            dataUi="用户页/节点/设置昵称弹窗"
            title="设置节点昵称"
            fieldLabel="节点昵称"
            primaryName={nicknameTargetNode ? nicknameTargetNode.display_name || nicknameTargetNode.name : ''}
            secondaryMeta={
              nicknameTargetNode
                ? `${nicknameTargetNode.protocol.toUpperCase()} · ${nicknameTargetNode.server}:${nicknameTargetNode.port}`
                : ''
            }
            initialNickname={
              nicknameTargetNode ? editTemplate.node_nicknames?.[String(nicknameTargetNode.id)] || '' : ''
            }
            saving={updateNodeNicknameMutation.isPending}
            onClose={() => setNicknameTargetNode(null)}
            onSave={(nickname) => {
              if (!activeUser || !nicknameTargetNode) return
              updateNodeNicknameMutation.mutate({
                pid: activeUser.id,
                nid: nicknameTargetNode.id,
                nickname,
              })
            }}
          />
          <NicknameDialog
            open={!!nicknameTargetGroup}
            dataUi="用户页/分组/设置昵称弹窗"
            title="设置分组昵称"
            fieldLabel="分组昵称"
            primaryName={nicknameTargetGroup?.name || ''}
            secondaryMeta={
              nicknameTargetGroup
                ? `${nicknameTargetGroup.strategy} · ${nicknameTargetGroup.matched_node_count} 节点`
                : ''
            }
            initialNickname={
              nicknameTargetGroup ? editTemplate.group_nicknames?.[String(nicknameTargetGroup.id)] || '' : ''
            }
            saving={updateGroupNicknameMutation.isPending}
            onClose={() => setNicknameTargetGroup(null)}
            onSave={(nickname) => {
              if (!activeUser || !nicknameTargetGroup) return
              updateGroupNicknameMutation.mutate({
                pid: activeUser.id,
                gid: nicknameTargetGroup.id,
                nickname,
              })
            }}
          />
        </>
      )}
    </div>
  )
}

function NicknameDialog({
  open,
  dataUi,
  title,
  fieldLabel,
  primaryName,
  secondaryMeta,
  initialNickname,
  saving,
  onClose,
  onSave,
}: {
  open: boolean
  dataUi: string
  title: string
  fieldLabel: string
  primaryName: string
  secondaryMeta: string
  initialNickname: string
  saving: boolean
  onClose: () => void
  onSave: (nickname: string) => void
}) {
  const [nickname, setNickname] = useState('')

  useEffect(() => {
    if (open) {
      setNickname(initialNickname)
    }
  }, [open, initialNickname])

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent data-ui={dataUi} className="max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            仅对当前用户生效，订阅下发时优先使用昵称；留空保存即可恢复原名。
          </DialogDescription>
        </DialogHeader>
        {open && (
          <div className="space-y-3 py-1">
            <div className="rounded-md border border-border bg-muted/40 px-3 py-2 text-xs space-y-0.5">
              <div className="font-medium truncate">{primaryName}</div>
              <div className="font-mono tabular-nums text-muted-foreground">{secondaryMeta}</div>
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{fieldLabel}</label>
              <Input
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                placeholder="输入自定义昵称（留空恢复原名）"
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    onSave(nickname)
                  }
                }}
              />
            </div>
          </div>
        )}
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="outline" onClick={onClose} disabled={saving}>
            取消
          </Button>
          <Button onClick={() => onSave(nickname)} disabled={saving}>
            {saving ? '保存中...' : '保存'}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function UserMetaDialog({
  open,
  onOpenChange,
  editingUser,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  editingUser: User | null
  onSaved: (p: User, isCreate: boolean) => void
}) {
  const { toast } = useToast()
  const [name, setName] = useState('')
  const [shortId, setShortId] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (open) {
      setName(editingUser?.name || '')
      setShortId(editingUser?.short_id || '')
    }
  }, [open, editingUser])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      if (editingUser) {
        const res = await api.put<{ item: User }>(`/api/users/${editingUser.id}`, {
          name,
          short_id: shortId,
        })
        toast('配置已更新', { type: 'success' })
        onSaved(res.item, false)
      } else {
        const res = await api.post<{ item: User }>('/api/users', { name, short_id: shortId })
        toast('配置已创建', { type: 'success' })
        onSaved(res.item, true)
      }
      setName('')
      setShortId('')
      onOpenChange(false)
    } catch (err: any) {
      toast(editingUser ? '更新失败' : '创建失败', { type: 'error', description: err.message })
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-ui="用户页/用户信息弹窗" className="max-w-md">
        <DialogHeader>
          <DialogTitle>配置</DialogTitle>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1">
            <label className="text-xs font-medium text-muted-foreground">名称</label>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 多端口出口池" required />
          </div>
          <div className="space-y-1">
            <label className="text-xs font-medium text-muted-foreground">标识（留空自动生成8位随机串）</label>
            <Input className="font-mono" value={shortId} onChange={(e) => setShortId(e.target.value)} placeholder="如 hk-pool" />
          </div>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? '保存中...' : '确定'}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function generateRandomUUID(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0
    const v = c === 'x' ? r : (r & 0x3) | 0x8
    return v.toString(16)
  })
}

function ListenerFormDialog({
  open,
  onOpenChange,
  profileId,
  defaultListenAddr,
  existingListeners,
  editing,
  groups,
  nodes,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  profileId: number
  defaultListenAddr: string
  existingListeners: UserListener[]
  editing: UserListener | null
  groups: NodeGroup[]
  nodes: ProxyNode[]
  onSaved: () => void
}) {
  const { toast } = useToast()
  const nextPort = useMemo(() => {
    if (existingListeners.length === 0) return 10801
    return Math.min(65535, Math.max(...existingListeners.map((l) => l.port)) + 1)
  }, [existingListeners])
  const [name, setName] = useState('')
  const [protocol, setProtocol] = useState<'mixed' | 'vless' | 'hysteria2'>('mixed')
  const [listenAddr, setListenAddr] = useState(defaultListenAddr)
  const [port, setPort] = useState(nextPort)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [uuid, setUuid] = useState('')
  const [transportType, setTransportType] = useState<'' | 'ws'>('')
  const [transportPath, setTransportPath] = useState('/ws')
  const [tlsEnabled, setTlsEnabled] = useState(false)
  const [certPath, setCertPath] = useState('')
  const [keyPath, setKeyPath] = useState('')
  const [obfsPassword, setObfsPassword] = useState('')
  const [masqueradeUrl, setMasqueradeUrl] = useState('')
  const [targetType, setTargetType] = useState<'group' | 'node' | 'direct' | 'reject'>('group')
  const [targetId, setTargetId] = useState<number>(0)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    if (editing) {
      const normalizedProto: 'mixed' | 'vless' | 'hysteria2' =
        editing.protocol === 'vless' || editing.protocol === 'hysteria2' ? editing.protocol : 'mixed'
      const cfg = editing.config || {}
      setName(editing.name)
      setProtocol(normalizedProto)
      setListenAddr(editing.listen_addr)
      setPort(editing.port)
      setUsername(editing.username || '')
      setPassword(editing.password || '')
      setUuid(cfg.uuid || '')
      setTransportType(cfg.transport_type === 'ws' ? 'ws' : '')
      setTransportPath(cfg.transport_path || '/ws')
      setTlsEnabled(normalizedProto === 'hysteria2' ? true : !!cfg.tls_enabled)
      setCertPath(cfg.cert_path || '')
      setKeyPath(cfg.key_path || '')
      setObfsPassword(cfg.obfs_password || '')
      setMasqueradeUrl(cfg.masquerade_url || '')
      setTargetType(editing.target_type)
      setTargetId(editing.target_id || 0)
    } else {
      setName('')
      setProtocol('mixed')
      setListenAddr(defaultListenAddr)
      setPort(nextPort)
      setUsername('')
      setPassword('')
      setUuid('')
      setTransportType('')
      setTransportPath('/ws')
      setTlsEnabled(false)
      setCertPath('')
      setKeyPath('')
      setObfsPassword('')
      setMasqueradeUrl('')
      setTargetType('group')
      setTargetId(groups[0]?.id || 0)
    }
  }, [editing, open])

  const handleProtocolChange = (next: 'mixed' | 'vless' | 'hysteria2') => {
    setProtocol(next)
    if (next === 'vless') {
      if (!uuid.trim()) setUuid(generateRandomUUID())
      if (!transportPath.trim()) setTransportPath('/ws')
    } else if (next === 'hysteria2') {
      setTlsEnabled(true)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if ((targetType === 'group' || targetType === 'node') && (!targetId || targetId <= 0)) {
      toast('请选择路由出口目标', { type: 'error' })
      return
    }
    let configPayload: ListenerConfig | undefined
    if (protocol === 'vless') {
      if (!uuid.trim()) {
        toast('VLESS 协议需要填写 UUID', { type: 'error' })
        return
      }
      if (tlsEnabled && (!certPath.trim() || !keyPath.trim())) {
        toast('开启 TLS 后需要填写证书路径与私钥路径', { type: 'error' })
        return
      }
      configPayload = {
        uuid: uuid.trim(),
        transport_type: transportType,
        transport_path: transportType === 'ws' ? transportPath.trim() || '/ws' : '',
        tls_enabled: tlsEnabled,
        cert_path: tlsEnabled ? certPath.trim() : '',
        key_path: tlsEnabled ? keyPath.trim() : '',
      }
    } else if (protocol === 'hysteria2') {
      if (!password.trim()) {
        toast('Hysteria2 协议需要填写密码', { type: 'error' })
        return
      }
      if (!certPath.trim() || !keyPath.trim()) {
        toast('Hysteria2 需要填写 TLS 证书路径与私钥路径', { type: 'error' })
        return
      }
      configPayload = {
        tls_enabled: true,
        cert_path: certPath.trim(),
        key_path: keyPath.trim(),
        obfs_password: obfsPassword.trim(),
        masquerade_url: masqueradeUrl.trim(),
      }
    }

    setSaving(true)
    try {
      const payload = {
        name,
        protocol,
        listen_addr: listenAddr,
        port: Number(port),
        username: protocol === 'hysteria2' ? '' : username,
        password: protocol === 'vless' ? '' : password,
        config: configPayload,
        target_type: targetType,
        target_id: targetType === 'group' || targetType === 'node' ? Number(targetId) : 0,
      }
      if (editing) {
        await api.put(`/api/users/${profileId}/listeners/${editing.id}`, payload)
        toast('端口监听已更新', { type: 'success' })
      } else {
        await api.post(`/api/users/${profileId}/listeners`, payload)
        toast('端口监听已添加', { type: 'success' })
      }
      onSaved()
      onOpenChange(false)
    } catch (err: any) {
      toast('保存失败', { type: 'error', description: err.message })
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-ui="用户页/端口监听/监听配置弹窗" className="max-w-lg max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>监听配置</DialogTitle>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-3.5 text-sm">
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">
                名称 <span className="text-rose-500">*</span>
              </label>
              <Input
                className="font-mono"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={protocol === 'vless' ? 'in_7711' : protocol === 'hysteria2' ? 'in_8443' : 'mixed-10801'}
                required
              />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">
                协议 <span className="text-rose-500">*</span>
              </label>
              <SelectNative value={protocol} onChange={(e) => handleProtocolChange(e.target.value as any)} required>
                <option value="mixed">Mixed (SOCKS+HTTP)</option>
                <option value="vless">VLESS (仅 Sing-box)</option>
                <option value="hysteria2">Hysteria2 (仅 Sing-box)</option>
              </SelectNative>
            </div>
            <div className="space-y-1">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-medium text-muted-foreground">监听地址</label>
                <div className="inline-flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setListenAddr('127.0.0.1')}
                    className="px-1.5 py-0.5 rounded text-[11px] bg-muted hover:bg-muted/80 text-foreground transition-colors"
                  >
                    本地
                  </button>
                  <button
                    type="button"
                    onClick={() => setListenAddr('')}
                    className="px-1.5 py-0.5 rounded text-[11px] bg-muted hover:bg-muted/80 text-foreground transition-colors"
                  >
                    不限
                  </button>
                </div>
              </div>
              <Input className="font-mono" value={listenAddr} onChange={(e) => setListenAddr(e.target.value)} placeholder="留空表示不限" />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">
                监听端口 <span className="text-rose-500">*</span>
              </label>
              <Input
                type="number"
                min={1}
                max={65535}
                className="font-mono tabular-nums"
                value={port}
                onChange={(e) => setPort(Number(e.target.value))}
                required
              />
            </div>

            {protocol === 'mixed' && (
              <>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">用户</label>
                  <Input className="font-mono" value={username} onChange={(e) => setUsername(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">密码</label>
                  <Input className="font-mono" value={password} onChange={(e) => setPassword(e.target.value)} />
                </div>
              </>
            )}

            {protocol === 'vless' && (
              <>
                <div className="col-span-2 space-y-1">
                  <div className="flex items-center justify-between gap-2">
                    <label className="text-xs font-medium text-muted-foreground">
                      UUID <span className="text-rose-500">*</span>
                    </label>
                    <button
                      type="button"
                      onClick={() => setUuid(generateRandomUUID())}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[11px] bg-muted hover:bg-muted/80 text-foreground transition-colors"
                    >
                      <RefreshCw className="h-2.5 w-2.5" />
                      随机生成
                    </button>
                  </div>
                  <Input className="font-mono" value={uuid} onChange={(e) => setUuid(e.target.value)} placeholder="xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx" required />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">用户名</label>
                  <Input className="font-mono" value={username} onChange={(e) => setUsername(e.target.value)} placeholder="可选，对应 users[0].name" />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">传输协议</label>
                  <SelectNative value={transportType} onChange={(e) => setTransportType(e.target.value as '' | 'ws')}>
                    <option value="">无 (TCP)</option>
                    <option value="ws">WebSocket (ws)</option>
                  </SelectNative>
                </div>
                {transportType === 'ws' && (
                  <div className="col-span-2 space-y-1">
                    <label className="text-xs font-medium text-muted-foreground">WebSocket Path</label>
                    <Input className="font-mono" value={transportPath} onChange={(e) => setTransportPath(e.target.value)} placeholder="/ws" />
                  </div>
                )}
                <div className="col-span-2 flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <div className="text-xs font-medium">启用 TLS</div>
                    <div className="text-[11px] text-muted-foreground">开启后需配置服务端证书与私钥路径</div>
                  </div>
                  <Switch checked={tlsEnabled} onCheckedChange={setTlsEnabled} />
                </div>
                {tlsEnabled && (
                  <>
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-muted-foreground">
                        证书路径 <span className="text-rose-500">*</span>
                      </label>
                      <Input className="font-mono" value={certPath} onChange={(e) => setCertPath(e.target.value)} placeholder="./certs/example.com/fullchain.pem" required />
                    </div>
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-muted-foreground">
                        私钥路径 <span className="text-rose-500">*</span>
                      </label>
                      <Input className="font-mono" value={keyPath} onChange={(e) => setKeyPath(e.target.value)} placeholder="./certs/example.com/privkey.pem" required />
                    </div>
                  </>
                )}
              </>
            )}

            {protocol === 'hysteria2' && (
              <>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">
                    密码 <span className="text-rose-500">*</span>
                  </label>
                  <Input className="font-mono" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="连接密码" required />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">Salamander 混淆密码</label>
                  <Input className="font-mono" value={obfsPassword} onChange={(e) => setObfsPassword(e.target.value)} placeholder="留空不启用 obfs" />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">
                    TLS 证书路径 <span className="text-rose-500">*</span>
                  </label>
                  <Input className="font-mono" value={certPath} onChange={(e) => setCertPath(e.target.value)} placeholder="./certs/example.com/fullchain.pem" required />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">
                    TLS 私钥路径 <span className="text-rose-500">*</span>
                  </label>
                  <Input className="font-mono" value={keyPath} onChange={(e) => setKeyPath(e.target.value)} placeholder="./certs/example.com/privkey.pem" required />
                </div>
                <div className="col-span-2 space-y-1">
                  <label className="text-xs font-medium text-muted-foreground">伪装代理 URL (Masquerade)</label>
                  <Input className="font-mono" value={masqueradeUrl} onChange={(e) => setMasqueradeUrl(e.target.value)} placeholder="可选，如 https://www.example.com（固定 alpn: h3, rewrite_host: true）" />
                </div>
              </>
            )}
            <div className="space-y-1">
              <label className="text-xs font-medium text-muted-foreground">
                路由出口类型 <span className="text-rose-500">*</span>
              </label>
              <SelectNative
                required
                value={targetType}
                onChange={(e) => {
                  const next = e.target.value as any
                  setTargetType(next)
                  if (next === 'group') setTargetId(groups[0]?.id || 0)
                  else if (next === 'node') setTargetId(nodes[0]?.id || 0)
                  else setTargetId(0)
                }}
              >
                <option value="group">分组</option>
                <option value="node">节点</option>
                <option value="direct">直连</option>
                <option value="reject">拒绝</option>
              </SelectNative>
            </div>
            {(targetType === 'group' || targetType === 'node') && (
              <div className="space-y-1">
                <label className="text-xs font-medium text-muted-foreground">
                  路由出口目标 <span className="text-rose-500">*</span>
                </label>
                {targetType === 'group' ? (
                  <SelectNative required value={targetId ? String(targetId) : ''} onChange={(e) => setTargetId(Number(e.target.value))}>
                    <option value="">请选择分组</option>
                    {groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name} ({g.matched_node_count})
                      </option>
                    ))}
                  </SelectNative>
                ) : (
                  <SelectNative required value={targetId ? String(targetId) : ''} onChange={(e) => setTargetId(Number(e.target.value))}>
                    <option value="">请选择节点</option>
                    {nodes.map((n) => (
                      <option key={n.id} value={n.id}>
                        {n.display_name || n.name}
                      </option>
                    ))}
                  </SelectNative>
                )}
              </div>
            )}
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? '保存中...' : '确定'}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ExtraPickerDialog<T extends { id: number }>({
  dataUi,
  title,
  searchPlaceholder,
  emptyText,
  selectedUnit,
  open,
  onOpenChange,
  items,
  selectedIds,
  filterItem,
  renderPrimary,
  renderSecondary,
  onConfirm,
}: {
  dataUi: string
  title: string
  searchPlaceholder: string
  emptyText: string
  selectedUnit: string
  open: boolean
  onOpenChange: (o: boolean) => void
  items: T[]
  selectedIds: number[]
  filterItem: (item: T, query: string) => boolean
  renderPrimary: (item: T) => string
  renderSecondary: (item: T) => string
  onConfirm: (ids: number[]) => void
}) {
  const [search, setSearch] = useState('')
  const [draft, setDraft] = useState<number[]>([])

  useEffect(() => {
    if (open) {
      setSearch('')
      setDraft(selectedIds)
    }
  }, [open, selectedIds])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return items
    return items.filter((item) => filterItem(item, q))
  }, [items, search, filterItem])

  const toggle = (id: number) =>
    setDraft((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-ui={dataUi} className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3 text-sm">
          <div className="relative">
            <Search className="h-3.5 w-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
            <Input
              className="pl-8 h-8 text-xs"
              placeholder={searchPlaceholder}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <div className="max-h-72 overflow-y-auto rounded-lg border border-border divide-y divide-border/60">
            {filtered.length === 0 ? (
              <div className="py-8 text-center text-xs text-muted-foreground">{emptyText}</div>
            ) : (
              filtered.map((item) => {
                const checked = draft.includes(item.id)
                return (
                  <button
                    type="button"
                    key={item.id}
                    onClick={() => toggle(item.id)}
                    className={cn(
                      'w-full flex items-center justify-between px-3 py-2 text-xs text-left transition-colors',
                      checked ? 'bg-blue-600/5 dark:bg-blue-500/10' : 'hover:bg-muted/50',
                    )}
                  >
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={cn(
                          'h-4 w-4 rounded border flex items-center justify-center shrink-0',
                          checked ? 'bg-blue-600 border-blue-600 text-white' : 'border-input',
                        )}
                      >
                        {checked && <Check className="h-3 w-3" />}
                      </span>
                      <span className="font-medium truncate">{renderPrimary(item)}</span>
                    </span>
                    <span className="font-mono text-[11px] text-muted-foreground shrink-0 ml-2">
                      {renderSecondary(item)}
                    </span>
                  </button>
                )
              })
            )}
          </div>
          <div className="flex items-center justify-between pt-1">
            <span className="text-xs text-muted-foreground">
              已选 {draft.length} {selectedUnit}
            </span>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
                取消
              </Button>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onConfirm(draft)
                  onOpenChange(false)
                }}
              >
                确定
              </Button>
            </div>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

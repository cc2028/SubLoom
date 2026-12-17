import React, { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { Server, Layers, Users, Rss, Clock, ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react'
import { api } from '@/api/client'
import type { DashboardData, SystemLog, SystemLogCategory } from '@/types'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

const PAGE_SIZE_OPTIONS = [20, 50, 100] as const

interface LogsPageResponse {
  items: SystemLog[]
  total: number
  page: number
  page_size: number
  total_pages: number
}

const LOG_FILTERS: Array<{ value: SystemLogCategory; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'user_pull', label: '用户' },
  { value: 'sub_sync', label: '订阅同步' },
  { value: 'node_probe', label: '延迟测试' },
]

function formatLogTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function getCategoryMeta(cat: SystemLog['category']): { label: string; variant: 'default' | 'emerald' | 'amber' | 'slate' } {
  switch (cat) {
    case 'user_pull':
      return { label: '用户', variant: 'default' }
    case 'sub_sync':
      return { label: '订阅同步', variant: 'emerald' }
    case 'node_probe':
      return { label: '延迟测试', variant: 'amber' }
    default:
      return { label: cat, variant: 'slate' }
  }
}

export function DashboardPage() {
  const navigate = useNavigate()
  const [logCategory, setLogCategory] = useState<SystemLogCategory>('all')
  const [logPage, setLogPage] = useState(1)
  const [logPageSize, setLogPageSize] = useState<number>(50)

  const { data, isLoading } = useQuery({
    queryKey: ['dashboard'],
    queryFn: () => api.get<DashboardData>('/api/dashboard'),
    refetchInterval: 30000,
  })

  const { data: logsData, isFetching: logsFetching } = useQuery({
    queryKey: ['dashboard-logs', logCategory, logPage, logPageSize],
    queryFn: () => {
      const params = new URLSearchParams({
        page: String(logPage),
        page_size: String(logPageSize),
      })
      if (logCategory !== 'all') {
        params.set('category', logCategory)
      }
      return api.get<LogsPageResponse>(`/api/logs?${params.toString()}`)
    },
    placeholderData: keepPreviousData,
    refetchInterval: 15000,
  })

  const totalLogs = logsData?.total ?? (logCategory === 'all' ? (data?.recent_logs?.length ?? 0) : 0)
  const totalPages = Math.max(1, logsData?.total_pages ?? 1)

  useEffect(() => {
    if (logsData && logsData.total_pages > 0 && logPage > logsData.total_pages) {
      setLogPage(logsData.total_pages)
    }
  }, [logsData, logPage])

  if (isLoading || !data) {
    return <div className="text-sm text-muted-foreground py-12 text-center">加载概览数据中...</div>
  }

  const { stats } = data
  const logs = logsData?.items ?? (logCategory === 'all' && logPage === 1 ? data.recent_logs ?? [] : [])

  const kpis = [
    {
      title: '用户',
      value: stats.total_users,
      icon: Users,
      color: 'text-teal-600 dark:text-teal-400 bg-teal-100 dark:bg-teal-500/15',
      to: '/users',
    },
    {
      title: '分组',
      value: stats.total_groups,
      icon: Layers,
      color: 'text-indigo-600 dark:text-indigo-400 bg-indigo-100 dark:bg-indigo-500/15',
      to: '/groups',
    },
    {
      title: '订阅',
      value: stats.total_subs,
      icon: Rss,
      color: 'text-emerald-600 dark:text-emerald-400 bg-emerald-100 dark:bg-emerald-500/15',
      to: '/nodes',
    },
    {
      title: '节点',
      value: stats.total_nodes,
      icon: Server,
      color: 'text-blue-600 dark:text-blue-400 bg-blue-100 dark:bg-blue-500/15',
      to: '/nodes',
    },
  ]

  return (
    <div
      data-ui="概述页"
      className="flex flex-col gap-4 h-[calc(100dvh-5.5rem)] md:h-[calc(100dvh-6.5rem)] min-h-[420px]"
    >
      {/* 4 KPI Cards */}
      <div data-ui="概述页/指标卡片区" className="shrink-0 grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        {kpis.map((item) => {
          const Icon = item.icon
          return (
            <Card
              key={item.title}
              className="cursor-pointer transition-all hover:border-blue-500/40 hover:shadow-md"
              onClick={() => navigate(item.to)}
            >
              <CardContent className="px-4 py-3">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-muted-foreground">{item.title}</span>
                  <div className={`h-7 w-7 rounded-md flex items-center justify-center ${item.color}`}>
                    <Icon className="h-3.5 w-3.5" />
                  </div>
                </div>
                <div className="mt-1.5 text-xl font-bold font-mono tabular-nums tracking-tight">{item.value}</div>
              </CardContent>
            </Card>
          )
        })}
      </div>

      {/* Unified Operational Logs */}
      <Card data-ui="概述页/日志" className="flex-1 min-h-0 flex flex-col overflow-hidden">
        <CardHeader className="shrink-0 px-4 py-3 border-b border-border/60 flex flex-row items-center justify-between gap-3 flex-wrap space-y-0">
          <CardTitle className="flex items-center gap-2 text-sm font-semibold">
            <Clock className="h-4 w-4 text-blue-600 dark:text-blue-400" />
            日志
            <span className="text-xs font-normal text-muted-foreground font-mono tabular-nums">
              共 {totalLogs} 条
            </span>
          </CardTitle>
          <div data-ui="概述页/日志/类型筛选" className="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5 gap-0.5">
            {LOG_FILTERS.map((f) => {
              const active = logCategory === f.value
              return (
                <button
                  key={f.value}
                  type="button"
                  onClick={() => {
                    setLogCategory(f.value)
                    setLogPage(1)
                  }}
                  className={`px-2.5 py-1 rounded text-xs font-medium transition-colors ${
                    active
                      ? 'bg-background text-foreground shadow-sm'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                >
                  {f.label}
                </button>
              )
            })}
          </div>
        </CardHeader>
        <CardContent className="flex-1 min-h-0 flex flex-col p-4">
          {logs.length === 0 ? (
            <div className="flex-1 flex items-center justify-center py-8 text-center text-sm text-muted-foreground">
              {logsFetching ? '加载中...' : '暂无'}
            </div>
          ) : (
            <div className="flex-1 min-h-0 overflow-auto">
              <table data-ui="概述页/日志/表格" className="w-full text-xs">
                <thead className="sticky top-0 bg-card z-10">
                  <tr className="border-b border-border text-muted-foreground text-left">
                    <th className="pb-2 pr-3 font-medium whitespace-nowrap">时间</th>
                    <th className="pb-2 pr-3 font-medium whitespace-nowrap">类型</th>
                    <th className="pb-2 pr-3 font-medium whitespace-nowrap">结果</th>
                    <th className="pb-2 font-medium">详情</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border/60">
                  {logs.map((log) => {
                    const catMeta = getCategoryMeta(log.category)
                    return (
                      <tr key={log.id} className="hover:bg-muted/40">
                        <td className="py-2 pr-3 font-mono tabular-nums text-muted-foreground whitespace-nowrap">
                          {formatLogTime(log.created_at)}
                        </td>
                        <td className="py-2 pr-3 whitespace-nowrap">
                          <Badge variant={catMeta.variant}>{catMeta.label}</Badge>
                        </td>
                        <td className="py-2 pr-3 whitespace-nowrap">
                          <Badge variant={log.success ? 'emerald' : 'red'}>
                            {log.success ? '成功' : '失败'}
                          </Badge>
                        </td>
                        <td className="py-2 font-mono text-foreground break-all">
                          {log.detail || log.summary}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}

          {totalLogs > 0 && (
            <div
              data-ui="概述页/日志/分页栏"
              className="shrink-0 mt-3 pt-3 border-t border-border/60 flex items-center justify-between gap-3 flex-wrap text-xs text-muted-foreground"
            >
              <div className="font-mono tabular-nums">
                共 {totalLogs} 条 · 第 {logPage} / {totalPages} 页
              </div>
              <div className="flex items-center gap-2 flex-wrap">
                <div className="inline-flex items-center gap-1">
                  <span>每页</span>
                  <div className="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5 gap-0.5">
                    {PAGE_SIZE_OPTIONS.map((sz) => (
                      <button
                        key={sz}
                        type="button"
                        onClick={() => {
                          setLogPageSize(sz)
                          setLogPage(1)
                        }}
                        className={`px-2 py-0.5 rounded font-mono tabular-nums transition-colors ${
                          logPageSize === sz
                            ? 'bg-background text-foreground shadow-sm'
                            : 'text-muted-foreground hover:text-foreground'
                        }`}
                      >
                        {sz}
                      </button>
                    ))}
                  </div>
                  <span>条</span>
                </div>
                <div className="inline-flex items-center gap-1">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2"
                    disabled={logPage <= 1 || logsFetching}
                    onClick={() => setLogPage(1)}
                    title="首页"
                  >
                    <ChevronsLeft className="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2"
                    disabled={logPage <= 1 || logsFetching}
                    onClick={() => setLogPage((p) => Math.max(1, p - 1))}
                    title="上一页"
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2"
                    disabled={logPage >= totalPages || logsFetching}
                    onClick={() => setLogPage((p) => Math.min(totalPages, p + 1))}
                    title="下一页"
                  >
                    <ChevronRight className="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2"
                    disabled={logPage >= totalPages || logsFetching}
                    onClick={() => setLogPage(totalPages)}
                    title="末页"
                  >
                    <ChevronsRight className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

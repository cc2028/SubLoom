import React, { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Save,
  Download,
  Upload,
  Cpu,
  CheckCircle2,
  AlertTriangle,
  Loader2,
  HelpCircle,
  SlidersHorizontal,
  Wrench,
} from 'lucide-react'
import { api, buildApiUrl, getAuthToken } from '@/api/client'
import type { AppSettings, ProberStatus } from '@/types'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useToast } from '@/components/ui/toast'

const COMMON_PROBE_URLS = [
  { label: 'Google (gstatic)', url: 'https://www.gstatic.com/generate_204' },
  { label: 'Google (cp)', url: 'https://connectivitycheck.gstatic.com/generate_204' },
  { label: 'Cloudflare', url: 'https://cp.cloudflare.com/generate_204' },
  { label: 'Apple', url: 'https://captive.apple.com/hotspot-detect.html' },
  { label: 'Microsoft', url: 'http://www.msftconnecttest.com/connecttest.txt' },
  { label: '华为', url: 'http://connectivitycheck.platform.hicloud.com/generate_204' },
  { label: '小米', url: 'http://connect.rom.miui.com/generate_204' },
]

const PROXY_PRESETS = [
  { label: 'socks5', value: 'socks5://127.0.0.1:7891' },
  { label: 'http', value: 'http://127.0.0.1:7890' },
  { label: 'https', value: 'https://127.0.0.1:7890' },
] as const

function validateProxyInput(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  try {
    const u = new URL(trimmed)
    const proto = u.protocol.toLowerCase()
    if (!['http:', 'https:', 'socks5:', 'socks5h:'].includes(proto)) {
      return '仅支持 socks5://、http:// 或 https:// 协议'
    }
    if (!u.hostname) {
      return '请输入有效的主机地址'
    }
    if (u.port) {
      const port = Number(u.port)
      if (!Number.isInteger(port) || port < 1 || port > 65535) {
        return '端口需在 1-65535 之间'
      }
    }
    return null
  } catch {
    return '代理地址格式无效，如 socks5://127.0.0.1:7891'
  }
}

function validateCustomUrlInput(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  try {
    const u = new URL(trimmed)
    const proto = u.protocol.toLowerCase()
    if (proto !== 'http:' && proto !== 'https:') {
      return '自定义地址仅支持 http:// 或 https://'
    }
    if (!u.hostname) {
      return '请输入有效的下载地址'
    }
    if (u.port) {
      const port = Number(u.port)
      if (!Number.isInteger(port) || port < 1 || port > 65535) {
        return '端口需在 1-65535 之间'
      }
    }
    return null
  } catch {
    return '自定义地址格式无效，请填写完整 URL'
  }
}

export function SettingsPage() {
  const { toast } = useToast()
  const qc = useQueryClient()
  const fileRef = useRef<HTMLInputElement>(null)
  const probeHelpRef = useRef<HTMLDivElement>(null)

  const { data } = useQuery({
    queryKey: ['settings'],
    queryFn: () => api.get<{ settings: AppSettings; prober_status: ProberStatus }>('/api/settings'),
  })

  const [form, setForm] = useState<AppSettings>({
    default_listen_addr: '127.0.0.1',
    probe_test_url: 'https://www.gstatic.com/generate_204',
    probe_download_url: 'https://speed.cloudflare.com/__down?bytes=5000000',
    probe_timeout_ms: 5000,
    probe_download_timeout_ms: 8000,
    probe_concurrency: 10,
    probe_download_concurrency: 2,
    public_base_url: '',
  })

  const [probeHelpOpen, setProbeHelpOpen] = useState(false)
  const [repairOpen, setRepairOpen] = useState(false)
  const [proxyUrl, setProxyUrl] = useState('')
  const [customMihomoUrl, setCustomMihomoUrl] = useState('')

  useEffect(() => {
    if (data?.settings) {
      setForm(data.settings)
    }
  }, [data])

  useEffect(() => {
    if (!probeHelpOpen) return
    const handleOutside = (e: MouseEvent) => {
      if (probeHelpRef.current && !probeHelpRef.current.contains(e.target as Node)) {
        setProbeHelpOpen(false)
      }
    }
    document.addEventListener('mousedown', handleOutside)
    return () => document.removeEventListener('mousedown', handleOutside)
  }, [probeHelpOpen])

  const saveSettings = useMutation({
    mutationFn: (payload: AppSettings) => api.put('/api/settings', payload),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['settings'] })
      toast('配置已保存', { type: 'success' })
    },
    onError: (e: any) => toast('保存失败', { type: 'error', description: e.message }),
  })

  const downloadMihomo = useMutation({
    mutationFn: () =>
      api.post<{ status: ProberStatus; message: string }>('/api/prober/mihomo/download', {
        proxy_url: proxyUrl.trim(),
        custom_url: customMihomoUrl.trim(),
      }),
    onSuccess: (res) => {
      qc.setQueryData(['probe-status'], res.status)
      qc.invalidateQueries({ queryKey: ['settings'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      qc.invalidateQueries({ queryKey: ['probe-status'] })
      setRepairOpen(false)
      toast('mihomo 内核下载成功', {
        type: 'success',
        description: res.status.mihomo_version || undefined,
      })
    },
    onError: (e: any) => toast('下载 mihomo 失败', { type: 'error', description: e.message }),
  })

  const proxyError = validateProxyInput(proxyUrl)
  const customUrlError = validateCustomUrlInput(customMihomoUrl)
  const canSubmitRepair = !proxyError && !customUrlError && !downloadMihomo.isPending

  const handleRepair = () => {
    if (proxyError || customUrlError) return
    downloadMihomo.mutate()
  }

  const handleExport = async () => {
    try {
      const token = getAuthToken()
      const resp = await fetch(buildApiUrl('/api/backup/export'), {
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      })
      if (!resp.ok) throw new Error('导出失败')
      const blob = await resp.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `subloom-backup-${new Date().toISOString().slice(0, 10)}.json`
      a.click()
      URL.revokeObjectURL(url)
      toast('备份文件已开始下载', { type: 'success' })
    } catch (e: any) {
      toast('导出失败', { type: 'error', description: e.message })
    }
  }

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    try {
      const text = await file.text()
      const json = JSON.parse(text)
      if (!window.confirm('导入备份将覆盖当前全部订阅、节点、分组与用户配置，确定继续？')) {
        return
      }
      const res = await api.post<any>('/api/backup/import', json)
      qc.invalidateQueries()
      toast('备份恢复成功', {
        type: 'success',
        description: `已恢复 ${res.subscriptions} 个订阅、${res.nodes} 个节点、${res.groups} 个分组、${res.users} 个用户`,
      })
    } catch (err: any) {
      toast('导入备份失败', { type: 'error', description: err.message })
    } finally {
      if (fileRef.current) fileRef.current.value = ''
    }
  }

  const proberStatus = data?.prober_status

  return (
    <div data-ui="配置页" className="space-y-6 max-w-4xl">
      {/* Global Defaults */}
      <Card data-ui="配置页/全局默认参数">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <SlidersHorizontal className="h-4 w-4 text-blue-600 dark:text-blue-400" />
            全局默认参数
          </CardTitle>
          <CardDescription>配置新建监听默认绑定地址、订阅域名及节点测速超时/并发策略</CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div data-ui="配置页/全局默认参数/默认监听地址" className="space-y-1.5">
              <div className="flex items-center gap-2 min-h-[22px]">
                <label className="text-xs font-medium text-muted-foreground">默认监听地址</label>
                <div className="inline-flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setForm({ ...form, default_listen_addr: '127.0.0.1' })}
                    className="px-1.5 py-0.5 rounded text-[11px] bg-muted hover:bg-muted/80 text-foreground transition-colors"
                  >
                    本地
                  </button>
                  <button
                    type="button"
                    onClick={() => setForm({ ...form, default_listen_addr: '' })}
                    className="px-1.5 py-0.5 rounded text-[11px] bg-muted hover:bg-muted/80 text-foreground transition-colors"
                  >
                    不限
                  </button>
                </div>
              </div>
              <Input
                className="font-mono"
                value={form.default_listen_addr}
                onChange={(e) => setForm({ ...form, default_listen_addr: e.target.value })}
                placeholder="留空表示不限"
              />
            </div>

            <div data-ui="配置页/全局默认参数/订阅域名" className="space-y-1.5">
              <div className="flex items-center min-h-[22px]">
                <label className="text-xs font-medium text-muted-foreground">订阅域名（可选）</label>
              </div>
              <Input
                className="font-mono"
                value={form.public_base_url}
                onChange={(e) => setForm({ ...form, public_base_url: e.target.value })}
                placeholder="留空使用当前访问"
              />
            </div>

            <div data-ui="配置页/全局默认参数/延迟测活URL" className="space-y-1.5 md:col-span-2">
              <div className="flex items-center gap-1.5">
                <label className="text-xs font-medium text-muted-foreground">延迟测活 URL（URL-Test 204）</label>
                <div ref={probeHelpRef} className="relative inline-flex items-center">
                  <button
                    type="button"
                    onClick={() => setProbeHelpOpen((v) => !v)}
                    className="inline-flex items-center justify-center text-muted-foreground hover:text-foreground transition-colors"
                    title="选择常用服务商 204 测活地址"
                  >
                    <HelpCircle className="h-3.5 w-3.5" />
                  </button>
                  {probeHelpOpen && (
                    <div
                      data-ui="配置页/全局默认参数/常用204列表"
                      className="absolute left-0 top-full mt-1.5 w-80 sm:w-96 rounded-lg border border-border bg-popover p-2.5 text-xs text-popover-foreground shadow-lg z-50 space-y-1"
                    >
                      <div className="px-1.5 pb-1 font-semibold text-foreground">常用服务商 204 测活地址（点击填入）：</div>
                      <div className="space-y-0.5">
                        {COMMON_PROBE_URLS.map((item) => (
                          <button
                            key={item.url}
                            type="button"
                            onClick={() => {
                              setForm({ ...form, probe_test_url: item.url })
                              setProbeHelpOpen(false)
                            }}
                            className="w-full text-left px-2 py-1.5 rounded hover:bg-muted/70 transition-colors flex flex-col gap-0.5"
                          >
                            <span className="font-medium text-foreground">{item.label}</span>
                            <span className="font-mono text-[11px] text-muted-foreground break-all">{item.url}</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              </div>
              <Input
                className="font-mono"
                value={form.probe_test_url}
                onChange={(e) => setForm({ ...form, probe_test_url: e.target.value })}
              />
            </div>

            <div className="space-y-1.5 md:col-span-2">
              <label className="text-xs font-medium text-muted-foreground">吞吐测速下载 URL（仅 Mihomo 模式生效）</label>
              <Input
                className="font-mono"
                value={form.probe_download_url}
                onChange={(e) => setForm({ ...form, probe_download_url: e.target.value })}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">延迟测活超时 (ms)</label>
              <Input
                type="number"
                className="font-mono tabular-nums"
                value={form.probe_timeout_ms}
                onChange={(e) => setForm({ ...form, probe_timeout_ms: Number(e.target.value) })}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">吞吐测速单节点超时 (ms)</label>
              <Input
                type="number"
                className="font-mono tabular-nums"
                value={form.probe_download_timeout_ms}
                onChange={(e) => setForm({ ...form, probe_download_timeout_ms: Number(e.target.value) })}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">延迟并发工作数</label>
              <Input
                type="number"
                className="font-mono tabular-nums"
                value={form.probe_concurrency}
                onChange={(e) => setForm({ ...form, probe_concurrency: Number(e.target.value) })}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">吞吐测速并发数</label>
              <Input
                type="number"
                className="font-mono tabular-nums"
                value={form.probe_download_concurrency}
                onChange={(e) => setForm({ ...form, probe_download_concurrency: Number(e.target.value) })}
              />
            </div>
          </div>

          <Button onClick={() => saveSettings.mutate(form)} disabled={saveSettings.isPending}>
            <Save className="h-4 w-4" />
            保存全局设置
          </Button>
        </CardContent>
      </Card>

      {/* Mihomo Kernel Status */}
      <Card data-ui="配置页/内核状态">
        <CardContent className="py-4">
          <div className="flex items-center justify-between gap-3 flex-wrap">
            <div className="flex items-center gap-2.5 text-sm">
              <Cpu className="h-4 w-4 text-blue-600 dark:text-blue-400 shrink-0" />
              <span className="font-semibold text-foreground">内核状态</span>
              {proberStatus ? (
                <>
                  {proberStatus.mihomo_available ? (
                    <CheckCircle2 className="h-4 w-4 text-emerald-500 shrink-0" />
                  ) : (
                    <AlertTriangle className="h-4 w-4 text-rose-500 shrink-0" />
                  )}
                  <Badge variant={proberStatus.mihomo_available ? 'emerald' : 'red'}>
                    {proberStatus.mihomo_available ? '正常' : '失败'}
                  </Badge>
                </>
              ) : (
                <span className="text-xs text-muted-foreground">检测中...</span>
              )}
            </div>

            {proberStatus && (
              <div className="flex items-center gap-3">
                {proberStatus.mihomo_available ? (
                  <span className="text-xs font-mono text-muted-foreground">
                    {proberStatus.mihomo_version || 'Mihomo 已就绪'}
                  </span>
                ) : (
                  <Button
                    data-ui="配置页/内核状态/修复按钮"
                    size="sm"
                    variant="outline"
                    onClick={() => setRepairOpen(true)}
                  >
                    <Wrench className="h-3.5 w-3.5" />
                    修复
                  </Button>
                )}
              </div>
            )}
          </div>
        </CardContent>
      </Card>

      {/* Repair Mihomo Modal */}
      <Dialog open={repairOpen} onOpenChange={setRepairOpen}>
        <DialogContent data-ui="配置页/内核状态/修复弹窗" className="max-w-md">
          <DialogHeader>
            <DialogTitle>修复 Mihomo 内核</DialogTitle>
          </DialogHeader>
          <div className="space-y-4">
            <div className="rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground space-y-1">
              <p>
                未检测到可用的 <code className="font-mono">mihomo</code> 内核，将下载至应用 <code className="font-mono">bin/mihomo</code>。
              </p>
              <p className="flex items-center gap-1.5 flex-wrap">
                <span>内核示例：</span>
                <code className="font-mono text-foreground font-medium">
                  {`mihomo-${proberStatus?.os || 'os'}-${proberStatus?.arch || 'arch'}-vX.XX`}
                </code>
              </p>
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">自定义地址（可选: .gz/.zip）</label>
              <Input
                className="font-mono text-xs"
                value={customMihomoUrl}
                onChange={(e) => setCustomMihomoUrl(e.target.value)}
                placeholder="留空则从 GitHub Releases 获取"
              />
              {customUrlError && (
                <p className="text-[11px] text-rose-500">{customUrlError}</p>
              )}
            </div>
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-medium text-muted-foreground">代理</label>
                <div className="flex items-center gap-1.5">
                  {PROXY_PRESETS.map((preset) => (
                    <Button
                      key={preset.label}
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-6 px-2 text-[11px] font-mono"
                      onClick={() => setProxyUrl(preset.value)}
                    >
                      {preset.label}
                    </Button>
                  ))}
                </div>
              </div>
              <Input
                className="font-mono text-xs"
                value={proxyUrl}
                onChange={(e) => setProxyUrl(e.target.value)}
                placeholder="如 socks5://127.0.0.1:7891"
              />
              {proxyError && (
                <p className="text-[11px] text-rose-500">{proxyError}</p>
              )}
            </div>
            <div className="flex items-center justify-end pt-1">
              <Button
                type="button"
                disabled={!canSubmitRepair}
                onClick={handleRepair}
              >
                {downloadMihomo.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Download className="h-3.5 w-3.5" />
                )}
                {downloadMihomo.isPending ? '修复中...' : '修复'}
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* Backup & Restore */}
      <Card data-ui="配置页/备份与恢复">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Download className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
            整库配置备份与恢复
          </CardTitle>
          <CardDescription>导出或恢复所有订阅、节点、分组、用户及端口监听（不含登录密码）</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-xs text-muted-foreground leading-relaxed">
            建议在进行大规模调整或迁移服务器前导出 JSON 快照。导入时会以事务方式完整替换现有业务配置。
          </p>
          <div className="flex flex-wrap gap-3">
            <Button variant="emerald" onClick={handleExport}>
              <Download className="h-4 w-4" />
              导出 JSON 备份
            </Button>
            <Button variant="outline" onClick={() => fileRef.current?.click()}>
              <Upload className="h-4 w-4" />
              导入 JSON 恢复
            </Button>
            <input ref={fileRef} type="file" accept="application/json" className="hidden" onChange={handleImportFile} />
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

import React, { useState } from 'react'
import { Radio, Lock, ArrowRight } from 'lucide-react'
import { api, setAuthToken } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

interface AuthPageProps {
  version: string
  onAuthenticated: () => void
}

export function AuthPage({ version, onAuthenticated }: AuthPageProps) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    if (!password) {
      setError('请输入密码')
      return
    }
    setLoading(true)
    try {
      const res = await api.post<{ ok: boolean; token?: string }>('/api/auth/login', { password })
      if (res?.token) {
        setAuthToken(res.token)
      }
      onAuthenticated()
    } catch (err: any) {
      setError(err?.message || '操作失败')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div data-ui="登录页" className="min-h-screen flex items-center justify-center bg-gradient-to-br from-slate-100 via-blue-50/40 to-emerald-50/40 dark:from-slate-950 dark:via-slate-900 dark:to-slate-950 p-4">
      <Card data-ui="登录页/表单卡片" className="w-full max-w-md shadow-xl border-slate-200/80 dark:border-slate-800">
        <CardHeader className="space-y-3 text-center pb-4">
          <div className="mx-auto h-12 w-12 rounded-xl bg-gradient-to-br from-blue-600 to-emerald-500 flex items-center justify-center text-white shadow-md">
            <Radio className="h-6 w-6" />
          </div>
          <div>
            <CardTitle className="text-xl">登录 SubLoom</CardTitle>
            <CardDescription className="mt-1.5">轻量订阅聚合与多 SOCKS 出口管理后台</CardDescription>
          </div>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">密码</label>
              <div className="relative">
                <Lock className="h-4 w-4 text-muted-foreground absolute left-3 top-2.5" />
                <Input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="请输入密码..."
                  className="pl-9 font-mono"
                  autoFocus
                  required
                />
              </div>
            </div>

            {error && (
              <div className="rounded-md bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 px-3 py-2 text-xs text-rose-700 dark:text-rose-300">
                {error}
              </div>
            )}

            <Button type="submit" className="w-full" disabled={loading}>
              {loading ? '处理中...' : '登录'}
              <ArrowRight className="h-4 w-4" />
            </Button>

            <div className="pt-1 text-center font-mono tabular-nums text-[11px] text-muted-foreground">
              SubLoom v{version}
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  )
}

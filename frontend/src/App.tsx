import React, { useEffect, useState } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { api, setAuthToken, setUnauthorizedHandler } from '@/api/client'
import { formatAppVersion } from '@/lib/utils'
import type { ProberStatus } from '@/types'
import { ThemeProvider } from '@/components/layout/ThemeProvider'
import { ToastProvider } from '@/components/ui/toast'
import { AppShell } from '@/components/layout/AppShell'
import { AuthPage } from '@/pages/auth/AuthPage'
import { DashboardPage } from '@/pages/dashboard/DashboardPage'
import { NodesPage } from '@/pages/nodes/NodesPage'
import { GroupsPage } from '@/pages/groups/GroupsPage'
import { UsersPage } from '@/pages/users/UsersPage'
import { SettingsPage } from '@/pages/settings/SettingsPage'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
})

const FALLBACK_APP_VERSION = formatAppVersion(import.meta.env.VITE_APP_VERSION || '1.0.0')

export function App() {
  const [authState, setAuthState] = useState<{ loading: boolean; authenticated: boolean; version: string }>({
    loading: true,
    authenticated: false,
    version: FALLBACK_APP_VERSION,
  })

  const checkAuth = async () => {
    try {
      const res = await api.get<{ initialized?: boolean; authenticated: boolean; version?: string }>('/api/auth/status')
      const resolvedVersion = formatAppVersion(res.version || FALLBACK_APP_VERSION)
      setAuthState({ loading: false, authenticated: res.authenticated, version: resolvedVersion })
    } catch {
      setAuthState({ loading: false, authenticated: false, version: FALLBACK_APP_VERSION })
    }
  }

  useEffect(() => {
    checkAuth()
    setUnauthorizedHandler(() => {
      setAuthToken(null)
      setAuthState((prev) => ({ ...prev, authenticated: false }))
    })
  }, [])

  useEffect(() => {
    if (!authState.authenticated) return
    queryClient.prefetchQuery({
      queryKey: ['probe-status'],
      queryFn: () => api.get<ProberStatus>('/api/nodes/probe/status'),
      staleTime: 5 * 60 * 1000,
    })
  }, [authState.authenticated])

  const handleLogout = async () => {
    await api.post('/api/auth/logout').catch(() => {})
    setAuthToken(null)
    queryClient.clear()
    setAuthState((prev) => ({ ...prev, authenticated: false }))
  }

  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <ToastProvider>
          {authState.loading ? (
            <div className="min-h-screen flex items-center justify-center text-sm text-muted-foreground">
              正在连接 SubLoom...
            </div>
          ) : !authState.authenticated ? (
            <AuthPage
              version={authState.version}
              onAuthenticated={() => {
                setAuthState((prev) => ({ ...prev, loading: false, authenticated: true }))
              }}
            />
          ) : (
            <BrowserRouter>
              <AppShell version={authState.version} onLogout={handleLogout}>
                <Routes>
                  <Route path="/" element={<DashboardPage />} />
                  <Route path="/nodes" element={<NodesPage />} />
                  <Route path="/groups" element={<GroupsPage />} />
                  <Route path="/users" element={<UsersPage />} />
                  <Route path="/settings" element={<SettingsPage />} />
                  <Route path="*" element={<Navigate to="/" replace />} />
                </Routes>
              </AppShell>
            </BrowserRouter>
          )}
        </ToastProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
}
export default App

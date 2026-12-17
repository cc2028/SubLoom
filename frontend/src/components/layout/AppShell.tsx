import React, { useState } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import {
  LayoutDashboard,
  Server,
  Layers,
  Users,
  Settings,
  PanelLeftClose,
  PanelLeftOpen,
  Sun,
  Moon,
  Monitor,
  LogOut,
  Menu,
  X,
  Radio,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { useTheme, type Theme } from './ThemeProvider'

interface AppShellProps {
  children: React.ReactNode
  version: string
  onLogout: () => void
}

const navItems = [
  { to: '/', label: '概述', short: '概述', icon: LayoutDashboard },
  { to: '/users', label: '用户', short: '用户', icon: Users },
  { to: '/groups', label: '分组', short: '分组', icon: Layers },
  { to: '/nodes', label: '节点', short: '节点', icon: Server },
  { to: '/settings', label: '配置', short: '配置', icon: Settings },
]

export function AppShell({ children, version, onLogout }: AppShellProps) {
  const [collapsed, setCollapsed] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)
  const { theme, setTheme } = useTheme()
  const location = useLocation()

  const activeNav = navItems.find((item) =>
    item.to === '/' ? location.pathname === '/' : location.pathname.startsWith(item.to),
  ) || navItems[0]

  const cycleTheme = () => {
    const order: Theme[] = ['light', 'dark', 'system']
    setTheme(order[(order.indexOf(theme) + 1) % order.length])
  }

  const ThemeIcon = theme === 'light' ? Sun : theme === 'dark' ? Moon : Monitor
  const themeLabel = theme === 'light' ? '浅色' : theme === 'dark' ? '深色' : '跟随系统'

  const renderNav = (onClickItem?: () => void) => (
    <nav className="flex-1 space-y-1 px-2.5 py-3">
      {navItems.map((item) => {
        const Icon = item.icon
        return (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.to === '/'}
            onClick={onClickItem}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium transition-colors',
                isActive
                  ? 'bg-blue-600/10 text-blue-600 dark:bg-blue-500/15 dark:text-blue-400'
                  : 'text-slate-600 hover:bg-slate-200/60 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100',
                collapsed && 'justify-center px-2',
              )
            }
            title={collapsed ? item.label : undefined}
          >
            <Icon className="h-4 w-4 shrink-0" />
            {!collapsed && <span className="truncate">{item.label}</span>}
          </NavLink>
        )
      })}
    </nav>
  )

  return (
    <div className="min-h-screen flex bg-background text-foreground">
      {/* Desktop Sidebar */}
      <aside
        data-ui="全局壳层/侧边栏"
        className={cn(
          'hidden md:flex flex-col border-r border-border bg-card/70 backdrop-blur transition-all duration-200 shrink-0 sticky top-0 h-screen',
          collapsed ? 'w-16' : 'w-44',
        )}
      >
        <div className={cn('h-14 flex items-center border-b border-border px-3', collapsed ? 'justify-center' : 'justify-between')}>
          {collapsed ? (
            <Button variant="ghost" size="icon" onClick={() => setCollapsed(false)} title="展开侧边栏">
              <PanelLeftOpen className="h-4 w-4 text-muted-foreground" />
            </Button>
          ) : (
            <>
              <div className="flex items-center gap-2 min-w-0">
                <div className="h-7 w-7 rounded-lg bg-gradient-to-br from-blue-600 to-emerald-500 flex items-center justify-center text-white shadow-sm shrink-0">
                  <Radio className="h-3.5 w-3.5" />
                </div>
                <div className="min-w-0">
                  <div className="font-semibold text-sm leading-tight truncate">SubLoom</div>
                </div>
              </div>
              <Button variant="ghost" size="icon" onClick={() => setCollapsed(true)} title="收起侧边栏">
                <PanelLeftClose className="h-4 w-4 text-muted-foreground" />
              </Button>
            </>
          )}
        </div>

        {renderNav()}
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 md:hidden flex">
          <div className="fixed inset-0 bg-slate-950/50" onClick={() => setMobileOpen(false)} />
          <aside className="relative z-10 w-52 bg-card border-r border-border flex flex-col h-full">
            <div className="h-14 flex items-center justify-between px-4 border-b border-border">
              <div className="flex items-center gap-2">
                <div className="h-7 w-7 rounded-md bg-gradient-to-br from-blue-600 to-emerald-500 flex items-center justify-center text-white">
                  <Radio className="h-4 w-4" />
                </div>
                <span className="font-semibold text-sm">SubLoom</span>
              </div>
              <Button variant="ghost" size="icon" onClick={() => setMobileOpen(false)}>
                <X className="h-4 w-4" />
              </Button>
            </div>
            {renderNav(() => setMobileOpen(false))}
          </aside>
        </div>
      )}

      {/* Main content area */}
      <div className="flex-1 flex flex-col min-w-0">
        <header data-ui="全局壳层/顶部栏" className="sticky top-0 z-30 h-14 border-b border-border bg-card/80 backdrop-blur px-4 md:px-6 flex items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <Button variant="ghost" size="icon" className="md:hidden" onClick={() => setMobileOpen(true)}>
              <Menu className="h-5 w-5" />
            </Button>
            <div className="flex items-center gap-2 text-sm">
              <span className="text-muted-foreground hidden sm:inline">SubLoom</span>
              <span className="text-muted-foreground/50 hidden sm:inline">/</span>
              <span className="font-semibold text-foreground truncate">{activeNav.label}</span>
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <span
              data-ui="全局壳层/顶部栏/版本号"
              className="px-2 py-0.5 rounded-md border border-border bg-muted/40 font-mono tabular-nums text-xs text-muted-foreground select-all"
              title={`当前版本 v${version}`}
            >
              v{version}
            </span>
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground"
              onClick={cycleTheme}
              title={`主题：${themeLabel}`}
              aria-label={`主题：${themeLabel}`}
            >
              <ThemeIcon className="h-4 w-4" />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground hover:text-rose-600 dark:hover:text-rose-400"
              onClick={onLogout}
              title="退出登录"
              aria-label="退出登录"
            >
              <LogOut className="h-4 w-4" />
            </Button>
          </div>
        </header>

        <main data-ui="全局壳层/主内容区" className="flex-1 p-4 md:p-6 max-w-[1600px] w-full mx-auto">{children}</main>
      </div>
    </div>
  )
}

import React, { createContext, useCallback, useContext, useState } from 'react'
import { CheckCircle2, AlertCircle, Info, X } from 'lucide-react'
import { cn } from '@/lib/utils'

type ToastType = 'success' | 'error' | 'info'

interface ToastItem {
  id: number
  type: ToastType
  title: string
  description?: string
}

interface ToastContextValue {
  toast: (title: string, opts?: { type?: ToastType; description?: string }) => void
}

const ToastContext = createContext<ToastContextValue>({ toast: () => {} })

export function useToast() {
  return useContext(ToastContext)
}

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])

  const toast = useCallback((title: string, opts?: { type?: ToastType; description?: string }) => {
    const id = Date.now() + Math.random()
    const item: ToastItem = {
      id,
      type: opts?.type || 'info',
      title,
      description: opts?.description,
    }
    setItems((prev) => [...prev.slice(-3), item])
    setTimeout(() => {
      setItems((prev) => prev.filter((x) => x.id !== id))
    }, 3600)
  }, [])

  const remove = (id: number) => setItems((prev) => prev.filter((x) => x.id !== id))

  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      <div className="fixed top-4 left-1/2 -translate-x-1/2 z-[100] flex flex-col gap-2 w-80 max-w-[calc(100vw-2rem)] pointer-events-none">
        {items.map((item) => (
          <div
            key={item.id}
            className={cn(
              'pointer-events-auto flex items-start gap-2.5 rounded-lg border bg-card p-3.5 shadow-lg text-sm',
              item.type === 'success' && 'border-emerald-500/40',
              item.type === 'error' && 'border-rose-500/40',
              item.type === 'info' && 'border-blue-500/40',
            )}
          >
            {item.type === 'success' && <CheckCircle2 className="h-4 w-4 text-emerald-500 shrink-0 mt-0.5" />}
            {item.type === 'error' && <AlertCircle className="h-4 w-4 text-rose-500 shrink-0 mt-0.5" />}
            {item.type === 'info' && <Info className="h-4 w-4 text-blue-500 shrink-0 mt-0.5" />}
            <div className="flex-1 min-w-0">
              <p className="font-medium text-foreground">{item.title}</p>
              {item.description && <p className="text-xs text-muted-foreground mt-0.5 break-words">{item.description}</p>}
            </div>
            <button onClick={() => remove(item.id)} className="text-muted-foreground hover:text-foreground">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}

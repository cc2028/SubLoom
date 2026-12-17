import { useRef, useState } from 'react'
import type React from 'react'

interface UseReorderableListOptions<T extends { id: number }> {
  items: T[]
  enabled?: boolean
  onReorder: (orderedIds: number[], nextItems: T[]) => void
}

/**
 * Provides handle-gated HTML5 drag-and-drop reordering for lists and table rows.
 */
export function useReorderableList<T extends { id: number }>({
  items,
  enabled = true,
  onReorder,
}: UseReorderableListOptions<T>) {
  const [draggingId, setDraggingId] = useState<number | null>(null)
  const [dragOverId, setDragOverId] = useState<number | null>(null)
  const allowDragIdRef = useRef<number | null>(null)

  const resetDrag = () => {
    allowDragIdRef.current = null
    setDraggingId(null)
    setDragOverId(null)
  }

  const getRowProps = (id: number) => ({
    draggable: enabled,
    onDragStart: (e: React.DragEvent) => {
      if (!enabled || allowDragIdRef.current !== id) {
        e.preventDefault()
        return
      }
      setDraggingId(id)
      setDragOverId(id)
      e.dataTransfer.effectAllowed = 'move'
      e.dataTransfer.setData('text/plain', String(id))
    },
    onDragOver: (e: React.DragEvent) => {
      if (!enabled || draggingId === null) return
      e.preventDefault()
      e.dataTransfer.dropEffect = 'move'
      if (dragOverId !== id) {
        setDragOverId(id)
      }
    },
    onDrop: (e: React.DragEvent) => {
      if (!enabled || draggingId === null) return
      e.preventDefault()
      if (draggingId !== id) {
        const fromIndex = items.findIndex((item) => item.id === draggingId)
        const toIndex = items.findIndex((item) => item.id === id)
        if (fromIndex !== -1 && toIndex !== -1) {
          const next = [...items]
          const [moved] = next.splice(fromIndex, 1)
          next.splice(toIndex, 0, moved)
          onReorder(
            next.map((item) => item.id),
            next,
          )
        }
      }
      resetDrag()
    },
    onDragEnd: () => {
      resetDrag()
    },
  })

  const getHandleProps = (id: number) => ({
    onPointerDown: (e: React.PointerEvent) => {
      e.stopPropagation()
      if (enabled) {
        allowDragIdRef.current = id
      }
    },
    onClick: (e: React.MouseEvent) => {
      e.stopPropagation()
    },
  })

  return {
    draggingId,
    dragOverId,
    getRowProps,
    getHandleProps,
  }
}

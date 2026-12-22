import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'

/**
 * A list that is steered from a field: the focus stays where one types, the arrows move the choice, and
 * the first row is chosen until they do, or the one to `start` from. The row that is chosen is the one
 * with `data-chosen`. When the first is not `ready` none is, and Enter chooses it like an arrow.
 */
export function useChoices(ids: string[], choose: (id: string, newTab: boolean) => void, { start = null, ready = true }: { start?: string | null; ready?: boolean } = {}) {
  const [at, setAt] = useState(start)
  const list = useRef<HTMLDivElement>(null)
  // Rows that pass under a pointer at rest are not pointed at.
  const pointer = useRef({ x: -1, y: -1 })
  // The list follows the keys, never the pointer: what is pointed at stays where it is.
  const follow = useRef(start !== null)
  const chosen = at !== null && ids.includes(at) ? at : ready ? ids[0] : undefined

  useEffect(() => {
    if (follow.current) (list.current?.querySelector('[data-chosen]') ?? list.current?.firstElementChild)?.scrollIntoView({ block: 'nearest' })
    follow.current = false
  })

  const move = (to: number) => {
    follow.current = true
    setAt(ids[Math.max(0, Math.min(ids.length - 1, to))] ?? null)
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || ids.length === 0) return
    const i = chosen === undefined ? -1 : ids.indexOf(chosen)
    const key = e.ctrlKey && !e.metaKey ? { n: 'ArrowDown', p: 'ArrowUp' }[e.key] ?? e.key : e.key
    if (key === 'ArrowDown') move(e.metaKey ? ids.length - 1 : (i + 1) % ids.length)
    else if (key === 'ArrowUp') move(e.metaKey ? 0 : i > 0 ? i - 1 : ids.length - 1)
    else if (key === 'PageDown') move(i + 8)
    else if (key === 'PageUp') move(i - 8)
    else if (key === 'Enter' && chosen === undefined) move(0)
    else if (key === 'Enter') choose(chosen!, e.metaKey || e.ctrlKey)
    else return
    e.preventDefault()
  }

  return {
    chosen,
    list,
    onKeyDown,
    /** Back to the first row: what is typed has changed. */
    reset: () => {
      follow.current = true
      setAt(null)
    },
    point: (id: string) => (e: PointerEvent) => {
      const { x, y } = pointer.current
      pointer.current = { x: e.clientX, y: e.clientY }
      if (x >= 0 && (x !== e.clientX || y !== e.clientY)) setAt(id)
    },
  }
}

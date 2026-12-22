import { useEffect, useLayoutEffect, useRef, type RefObject } from 'react'

/** A row of words that may be wider than its place brings the current one into sight: when it changes, and once the window is turned. */
export function useCurrentShown(row: RefObject<HTMLElement | null>) {
  const last = useRef<string | null>(null)
  const show = useRef(() => {
    const el = row.current
    const on = el?.querySelector<HTMLElement>('[aria-current="page"]')
    if (!el || !on) return
    last.current = on.textContent
    if (el.scrollWidth > el.clientWidth) el.scrollTo({ left: on.offsetLeft - (el.clientWidth - on.offsetWidth) / 2 })
  })
  // After every render, for the row does not know which of its words is current; it moves only when that has changed.
  useLayoutEffect(() => {
    if (row.current?.querySelector('[aria-current="page"]')?.textContent !== last.current) show.current()
  })
  useEffect(() => {
    if (!row.current) return
    const turned = new ResizeObserver(() => show.current())
    turned.observe(row.current)
    return () => turned.disconnect()
  }, [row])
}

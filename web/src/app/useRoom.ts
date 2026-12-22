import { useLayoutEffect, useRef } from 'react'

/**
 * How wide the first part of a row can be beside everything else in it, as `--room` on the row. CSS alone
 * can hold the middle part in the middle, or give the first what it needs, but not the one as long as the
 * other allows it.
 */
export function useRoom<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  useLayoutEffect(() => {
    const row = ref.current
    if (!row) return
    const others = [...row.children].slice(1)
    const measure = () => {
      const s = getComputedStyle(row)
      const gaps = [s.paddingLeft, s.paddingRight, ...others.map(() => s.columnGap)]
      const taken = gaps.reduce((sum, w) => sum + (parseFloat(w) || 0), 0) + others.reduce((sum, el) => sum + el.getBoundingClientRect().width, 0)
      row.style.setProperty('--room', `${Math.floor(row.clientWidth - taken)}px`)
    }
    measure()
    const resized = new ResizeObserver(measure)
    ;[row, ...others].forEach((el) => resized.observe(el))
    return () => resized.disconnect()
  }, [])
  return ref
}

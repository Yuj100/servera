import { useEffect, useState } from 'react'

/** How many rows a list had the last time it was shown, so that waiting for it has the same height; `first` before it ever was. */
export function useRowsLastTime(id: string, now: number | undefined, first = 4): number {
  const key = `servera.rows.${id}`
  const [before] = useState(() => {
    try {
      return Number(sessionStorage.getItem(key) ?? first)
    } catch {
      return first
    }
  })
  useEffect(() => {
    if (now === undefined) return
    try {
      sessionStorage.setItem(key, String(now))
    } catch {
      // private mode: the next wait shows as many as the first
    }
  }, [key, now])
  return before
}

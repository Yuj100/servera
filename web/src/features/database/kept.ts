import { useCallback, useState } from 'react'

const kept = new Map<string, unknown>()

/** Leaves a value for a part of the page that is not open yet. */
export const keep = (key: string, value: unknown) => void kept.set(key, value)

/** A state that is still there after coming back, as long as the window is open: a table's sort, its filters. */
export function useKept<T>(key: string, initial: T): [T, (v: T) => void] {
  const [value, setValue] = useState<T>(() => (kept.has(key) ? (kept.get(key) as T) : initial))
  return [
    value,
    useCallback(
      (v: T) => {
        kept.set(key, v)
        setValue(v)
      },
      [key],
    ),
  ]
}

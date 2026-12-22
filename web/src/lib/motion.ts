import { useCallback, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'

/** Whether the person asked for less motion: what moves then only changes. */
export const still = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches
/** How the page goes to something on it. */
export const scrolling = (): ScrollBehavior => (still() ? 'auto' : 'smooth')

type ViewTransitionDocument = Document & { startViewTransition?: (cb: () => void) => { ready?: Promise<unknown> } }

/**
 * Runs a state change as a view transition where the browser has them (rows slide into or out of
 * their place instead of jumping), and plainly elsewhere or under Reduce Motion.
 */
export function withViewTransition(fn: () => void) {
  const doc = document as ViewTransitionDocument
  if (doc.startViewTransition && !still()) {
    // A page that cannot be seen skips its transition, and says so by failing.
    doc.startViewTransition(() => flushSync(fn)).ready?.catch(() => {})
  } else {
    fn()
  }
}

/**
 * A confirmation that shows for a moment and goes (NN/g: feedback at the point of interaction,
 * brief, never in the way). `flash()` turns it on; it turns itself off after `ms`.
 */
export function useFlash(ms = 1600): [boolean, () => void] {
  const [on, setOn] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const flash = useCallback(() => {
    clearTimeout(timer.current)
    setOn(true)
    timer.current = setTimeout(() => setOn(false), ms)
  }, [ms])
  return [on, flash]
}

/** The key of the row that was just added, for a moment, so the list can mark where it went. */
export function useFresh(ms = 1800): [string | null, (key: string) => void] {
  const [key, setKey] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const mark = useCallback(
    (k: string) => {
      clearTimeout(timer.current)
      setKey(k)
      timer.current = setTimeout(() => setKey(null), ms)
    },
    [ms],
  )
  return [key, mark]
}

/** How long a double click may take, in ms. What comes in the place of what was pressed is deaf that long. */
export const DOUBLE_CLICK = 500

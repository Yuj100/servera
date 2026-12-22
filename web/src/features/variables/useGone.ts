import { useEffect, useEffectEvent, useRef } from 'react'

/**
 * Runs once its component has left the page. Going back, by a key or a gesture, takes no focus from a
 * field, so nothing else says that what was typed there was left.
 */
export function useGone(fn: () => void) {
  const gone = useEffectEvent(fn)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => {
    clearTimeout(timer.current) // StrictMode takes it off once and puts it back
    return () => void (timer.current = setTimeout(() => gone()))
  }, [])
}

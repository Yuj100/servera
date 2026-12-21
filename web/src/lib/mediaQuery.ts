import { useCallback, useSyncExternalStore } from 'react'

/** Whether a CSS media query holds, followed as the window changes. */
export function useMediaQuery(query: string): boolean {
  const subscribe = useCallback(
    (changed: () => void) => {
      const mq = window.matchMedia(query)
      mq.addEventListener('change', changed)
      return () => mq.removeEventListener('change', changed)
    },
    [query],
  )
  return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches)
}

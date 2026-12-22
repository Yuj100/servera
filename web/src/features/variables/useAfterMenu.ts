import { useMemo, useRef } from 'react'

/**
 * What an item of a menu opens, a field or a question, takes the focus, which the menu holds until it
 * is gone. So it waits for that; the menu's button has the focus by then, and gets it back later.
 */
export function useAfterMenu() {
  const next = useRef<(() => void) | null>(null)
  return useMemo(
    () => ({
      then: (fn: () => void) => void (next.current = fn),
      onCloseAutoFocus: () => {
        next.current?.()
        next.current = null
      },
    }),
    [],
  )
}

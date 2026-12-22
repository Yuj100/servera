import { useLayoutEffect, useRef, type RefObject } from 'react'

/** For what stands beside a list: whoever closes it from inside goes on in the list, with the arrow keys. */
export function useBackToList(): RefObject<HTMLElement | null> {
  const box = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const el = box.current
    // This runs while it still stands there and still has the focus.
    return () => {
      if (el?.contains(document.activeElement)) el.parentElement?.querySelector<HTMLElement>('[role=listbox]')?.focus({ preventScroll: true })
    }
  }, [])
  return box
}

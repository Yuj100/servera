import { useEffect, useMemo, useRef } from 'react'

/**
 * What the pointer holds down. A field that closes because something else is pressed must wait until
 * the press is over, or that something moves away from under the pointer; and Safari does not say in
 * a blur which button took the focus.
 */
export function usePressed() {
  const down = useRef<Element | null>(null)
  useEffect(() => {
    const press = (e: PointerEvent) => void (down.current = e.target as Element)
    const release = () => void (down.current = null)
    window.addEventListener('pointerdown', press, true)
    window.addEventListener('pointerup', release, true)
    window.addEventListener('pointercancel', release, true)
    return () => {
      window.removeEventListener('pointerdown', press, true)
      window.removeEventListener('pointerup', release, true)
      window.removeEventListener('pointercancel', release, true)
    }
  }, [])
  return useMemo(
    () => ({
      what: () => down.current,
      /** Now, or as soon as the pointer is up and its click was handled. */
      after: (fn: () => void) => {
        if (!down.current) return fn()
        const done = () => {
          window.removeEventListener('pointerup', done)
          window.removeEventListener('pointercancel', done)
          setTimeout(fn)
        }
        window.addEventListener('pointerup', done)
        window.addEventListener('pointercancel', done)
      },
    }),
    [],
  )
}

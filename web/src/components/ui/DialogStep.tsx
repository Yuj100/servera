import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react'

const field = 'input:not([type=hidden]):not([disabled]):not([readonly]), textarea:not([disabled]), select:not([disabled])'

/**
 * One step of a dialog that walks through something. The next step appears in its place, the dialog
 * grows or shrinks to it instead of jumping, and typing goes to its first field.
 */
export function DialogStep({ step, children }: { step: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const height = useRef(0)
  const shown = useRef(step)

  // Its height while a step is open, so that the next one starts from there.
  useEffect(() => {
    const dialog = ref.current?.closest<HTMLElement>('[role=dialog]')
    if (!dialog) return
    const seen = new ResizeObserver(() => (height.current = dialog.offsetHeight))
    seen.observe(dialog)
    return () => seen.disconnect()
  }, [])

  useLayoutEffect(() => {
    if (shown.current === step) return
    shown.current = step
    const dialog = ref.current?.closest<HTMLElement>('[role=dialog]')
    if (!dialog) return
    for (const a of dialog.getAnimations()) if (a.id === 'step') a.cancel()
    const [from, to] = [height.current, dialog.offsetHeight]
    if (from && from !== to && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      dialog.animate([{ height: `${from}px` }, { height: `${to}px` }], { id: 'step', duration: 280, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' })
    }
    ;(ref.current?.querySelector<HTMLElement>(field) ?? dialog).focus({ preventScroll: true })
  }, [step])

  return (
    <div key={step} ref={ref} className="animate-fade-in">
      {children}
    </div>
  )
}

import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react'
import { still } from '@/lib/motion'
import { swallowSecond } from '@/lib/secondClick'

const field = 'input:not([type=hidden]):not([disabled]):not([readonly]), textarea:not([disabled]), select:not([disabled])'

/**
 * One step of a dialog that walks through something. The next step appears in its place, the dialog
 * grows or shrinks to it instead of jumping, and typing goes to its first field. The second half of a
 * double click answers nothing in it, and does not close the dialog that shrank away from under it.
 */
export function DialogStep({ step, children }: { step: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const size = useRef({ width: 0, height: 0 })
  const shown = useRef(step)

  // Its size while a step is open, so that the next one starts from there.
  useEffect(() => {
    const dialog = ref.current?.closest<HTMLElement>('[role=dialog]')
    if (!dialog) return
    const seen = new ResizeObserver(() => (size.current = { width: dialog.offsetWidth, height: dialog.offsetHeight }))
    seen.observe(dialog)
    return () => seen.disconnect()
  }, [])

  useLayoutEffect(() => {
    if (shown.current === step) return
    shown.current = step
    swallowSecond()
    const dialog = ref.current?.closest<HTMLElement>('[role=dialog]')
    if (!dialog) return
    for (const a of dialog.getAnimations()) if (a.id === 'step') a.cancel()
    const from = size.current
    const to = { width: dialog.offsetWidth, height: dialog.offsetHeight }
    if (from.height && (from.height !== to.height || from.width !== to.width) && !still()) {
      const frame = ({ width, height }: typeof to) => ({ maxWidth: `${width}px`, height: `${height}px` })
      dialog.animate([frame(from), frame(to)], { id: 'step', duration: 280, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' })
    }
    ;(ref.current?.querySelector<HTMLElement>(field) ?? dialog).focus({ preventScroll: true })
  }, [step])

  return (
    <div key={step} ref={ref} className="animate-fade-in">
      {children}
    </div>
  )
}

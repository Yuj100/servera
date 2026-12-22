import { ChevronLeft } from 'lucide-react'
import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode, type SyntheticEvent } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { cn } from '@/lib/cn'
import { DOUBLE_CLICK, still } from '@/lib/motion'

/** What it covered settles into its place again (`farther` in index.css). */
const BACK = [{ transform: 'scale(1.015)', opacity: 0 }, { transform: 'none', opacity: 1 }]

/**
 * One step closer still, over the page it was opened from: a deployment, a terminal. The arrow or
 * Escape goes back; the page underneath kept its place, and nothing in it can be reached until then.
 * It covers what stands before it in its parent. `atOnce`: it is there with its page, as when its
 * address is opened, so it does not come up over it.
 */
export function Closer({ title, aside, atOnce = false, onClose, children }: { title: ReactNode; aside?: ReactNode; atOnce?: boolean; onClose: () => void; children: ReactNode }) {
  const name = useId()
  const box = useRef<HTMLElement>(null)
  const [comes] = useState(!atOnce)
  // What had the keyboard: a field in here may take it before anything is on the screen.
  const [from] = useState(() => document.activeElement)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const under: HTMLElement[] = []
    for (let s = el.previousElementSibling; s; s = s.previousElementSibling) if (s instanceof HTMLElement && !s.inert) under.push(s)
    for (const s of under) s.inert = true
    if (!el.contains(document.activeElement)) el.focus({ preventScroll: true })
    return () => {
      const mine = el.contains(document.activeElement) || document.activeElement === document.body
      for (const s of under) {
        s.inert = false
        if (!still()) s.animate(BACK, { duration: 200, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' })
      }
      if (mine && from instanceof HTMLElement && from.isConnected) from.focus({ preventScroll: true })
    }
  }, [from])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"],[role="alertdialog"],[data-radix-popper-content-wrapper]')) return
      // Escape belongs to the program that runs in a terminal, and closes a search field first.
      if ((e.target as HTMLElement | null)?.closest?.('[data-escape]')) return
      e.stopImmediatePropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [onClose])
  // The second half of a double click on what opened it is not meant for what lies there now.
  const came = useRef(0)
  useEffect(() => {
    came.current = performance.now()
  }, [])
  const early = (e: SyntheticEvent) => {
    if (e.timeStamp - came.current > DOUBLE_CLICK) return
    e.preventDefault()
    e.stopPropagation()
  }
  return (
    <section
      ref={box}
      tabIndex={-1}
      aria-labelledby={name}
      onPointerDownCapture={early}
      onMouseDownCapture={early}
      onClickCapture={early}
      className={cn('absolute inset-0 z-10 flex flex-col bg-bg outline-none', comes && 'animate-closer')}
    >
      <header className="mx-auto mt-2 flex h-14 w-full shrink-0 items-center gap-2 px-3 sm:px-4">
        <IconButton label="Back" onClick={onClose}>
          <ChevronLeft className="size-5" />
        </IconButton>
        <h2 id={name} className="min-w-0 flex-1 truncate text-subtitle font-semibold">
          {title}
        </h2>
        {aside}
      </header>
      <div className="min-h-0 flex-1">{children}</div>
    </section>
  )
}

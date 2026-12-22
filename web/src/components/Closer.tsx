import { ChevronLeft } from 'lucide-react'
import { useEffect, useRef, type ReactNode, type SyntheticEvent } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { DOUBLE_CLICK } from '@/lib/motion'

/**
 * One step closer still, over the page it was opened from: a deployment, a terminal. The arrow or
 * Escape goes back; the page underneath kept its place.
 */
export function Closer({ title, aside, onClose, children }: { title: ReactNode; aside?: ReactNode; onClose: () => void; children: ReactNode }) {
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
    <section onPointerDownCapture={early} onMouseDownCapture={early} onClickCapture={early} className="absolute inset-0 z-10 flex flex-col bg-bg animate-closer">
      <header className="mx-auto mt-2 flex h-14 w-full shrink-0 items-center gap-2 px-3 sm:px-4">
        <IconButton label="Back" onClick={onClose}>
          <ChevronLeft className="size-5" />
        </IconButton>
        <h2 className="min-w-0 flex-1 truncate text-subtitle font-semibold">{title}</h2>
        {aside}
      </header>
      <div className="min-h-0 flex-1">{children}</div>
    </section>
  )
}

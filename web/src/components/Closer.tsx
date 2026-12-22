import { ArrowLeft } from 'lucide-react'
import { useEffect, type ReactNode } from 'react'
import { IconButton } from '@/components/ui/IconButton'

/**
 * One step closer still, over the page it was opened from: a deployment, a terminal. The arrow or
 * Escape goes back; the page underneath kept its place.
 */
export function Closer({ title, aside, onClose, children }: { title: ReactNode; aside?: ReactNode; onClose: () => void; children: ReactNode }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"],[role="alertdialog"],[data-radix-popper-content-wrapper]')) return
      // In a terminal Escape belongs to the program that runs there; a search field closes itself first.
      if ((e.target as HTMLElement | null)?.closest?.('.xterm, [data-escape]')) return
      e.stopImmediatePropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [onClose])
  return (
    <section className="absolute inset-0 z-10 flex flex-col bg-bg animate-closer">
      <header className="mx-auto mt-2 flex h-14 w-full shrink-0 items-center gap-2 px-3 sm:px-4">
        <IconButton label="Back" onClick={onClose}>
          <ArrowLeft className="size-[18px]" />
        </IconButton>
        <h2 className="min-w-0 flex-1 truncate text-subtitle font-semibold">{title}</h2>
        {aside}
      </header>
      <div className="min-h-0 flex-1">{children}</div>
    </section>
  )
}

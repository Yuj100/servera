import { useEffect, useRef } from 'react'
import { errorMessage } from '@/lib/api'
import { still } from '@/lib/motion'
import { ErrorState } from './EmptyState'

/** What went wrong with a form, above its buttons, and brought into view: the end of a long dialog is below the fold. */
export function FormError({ error }: { error: unknown }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const calm = still()
    ref.current?.scrollIntoView({ block: 'nearest', behavior: calm ? 'auto' : 'smooth' })
  }, [error])
  if (!error) return null
  return (
    // A dialog's buttons stay at its foot, over what scrolls below them.
    <div ref={ref} className="scroll-mb-24">
      <ErrorState message={errorMessage(error)} />
    </div>
  )
}

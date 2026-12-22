import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

/** Something that comes and goes between other things: it takes its room softly, so nothing jumps. */
export function Unfold({ open, id, children, className }: { open: boolean; id?: string; children: ReactNode; className?: string }) {
  return (
    <div
      id={id}
      inert={!open}
      className={cn('grid transition-[grid-template-rows,opacity] duration-surface', className)}
      style={{ gridTemplateRows: open ? '1fr' : '0fr', opacity: open ? 1 : 0 }}
    >
      <div className="min-h-0 overflow-hidden">{children}</div>
    </div>
  )
}

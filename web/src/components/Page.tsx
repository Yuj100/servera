import type { ReactNode, Ref } from 'react'
import { cn } from '@/lib/cn'

const widths = {
  /** Something to read or to set: one column, as wide as a line reads well. */
  column: 'max-w-[720px]',
  /** Cards and charts side by side. */
  wide: 'max-w-[1120px]',
  /** Rows as wide as the window: logs, tables. */
  full: '',
}

/**
 * A page under the bar (experience.md, "One frame"): it scrolls by itself, its content stands in one
 * column in the middle, and on a phone the end of it clears the places at the bottom.
 */
export function Page({
  children,
  width = 'column',
  className,
  ref,
}: {
  children: ReactNode
  width?: keyof typeof widths
  className?: string
  ref?: Ref<HTMLDivElement>
}) {
  return (
    <div ref={ref} className="h-full overflow-y-auto overscroll-contain">
      <div className={cn('mx-auto w-full px-5 pt-6 pb-(--foot) sm:px-8 sm:pt-10', widths[width], className)}>{children}</div>
    </div>
  )
}

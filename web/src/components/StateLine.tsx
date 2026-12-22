import type { ReactNode } from 'react'
import type { Tone } from '@/components/Pane'
import { cn } from '@/lib/cn'
import { toneBg } from '@/lib/status'

/**
 * The first line of a page that is about how something is: a dot, a large word or a few, and something
 * quiet beside them. `mark` stands in the dot's place, as the check of what is well.
 */
export function StateLine({ as: H = 'h1', tone = 'neutral', busy, mark, aside, className, children }: { as?: 'h1' | 'h2'; tone?: Tone; busy?: boolean; mark?: ReactNode; aside?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <H className={cn('flex min-h-9 min-w-0 gap-3.5 text-heading leading-tight font-semibold tracking-[-0.025em]', className)}>
      {/* As high as the first line, so that it stays beside it when the words go on. */}
      <span className="flex h-[1.25em] shrink-0 items-center">
        {mark ?? <span aria-hidden className={cn('is-now size-3 rounded-full transition-colors duration-surface', toneBg[tone], busy && 'animate-pulse-dot')} />}
      </span>
      <span className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="min-w-0 text-balance break-words">{children}</span>
        {aside && <span className="text-lead font-normal tracking-normal text-fg-muted tabular-nums">{aside}</span>}
      </span>
    </H>
  )
}

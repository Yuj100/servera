import { useEffect, useRef } from 'react'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { Ext } from '@/components/ui/Steps'
import { scrolling } from '@/lib/motion'
import { sentence } from '@/lib/sentence'
import type { ChannelProblem } from '@/lib/types'

/**
 * Why a check did not go through (a test message, a registry sign-in), and what to do; the other
 * side's own answer folds away below it.
 */
export function ProblemNote({ problem, raw }: { problem: ChannelProblem; raw?: string }) {
  // It appears under the form, often below the fold of the dialog: bring it into view, clear of the
  // dialog's actions, which stay at its foot.
  const ref = useRef<HTMLDivElement>(null)
  // A block body: scrollIntoView returns a promise in newer browsers, and an effect may only return
  // its clean-up.
  useEffect(() => {
    ref.current?.scrollIntoView({ block: 'nearest', behavior: scrolling() })
  }, [problem.summary])
  return (
    <div ref={ref} role="alert" className="flex scroll-mb-24 flex-col gap-1.5">
      <p className="text-body font-medium text-danger">{sentence(problem.summary)}</p>
      {problem.fix && <p className="text-body text-fg">{linked(sentence(problem.fix))}</p>}
      {raw && raw !== problem.summary && <ErrorDetails text={raw} label="What it answered" />}
    </div>
  )
}

/** A text with the addresses in it as links. */
const linked = (text: string) =>
  text.split(/(https:\/\/[^\s,)]*[^\s,).])/).map((part, i) =>
    i % 2 ? (
      <Ext key={i} href={part}>
        {part.slice('https://'.length)}
      </Ext>
    ) : (
      part
    ),
  )

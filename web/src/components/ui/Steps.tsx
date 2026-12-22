import type { ReactNode } from 'react'
import { DrawnCheck } from './DoneButton'
import { Spinner } from './Spinner'

/**
 * A few numbered steps: where a URL or token comes from, or what is about to happen. While it does,
 * `done` says how many are behind and `busy` that the next one is under way: they tick in place.
 */
export function Steps({ children, done = 0, busy }: { children: ReactNode[]; done?: number; busy?: boolean }) {
  return (
    <ol className="flex flex-col gap-2 text-body text-fg-muted">
      {children.map((c, i) => (
        <li key={i} className="flex items-start gap-3" aria-current={busy && i === done ? 'step' : undefined}>
          <span aria-hidden className="mt-px grid size-5 shrink-0 place-items-center rounded-full bg-surface-2 text-caption font-medium text-fg">
            {i < done ? <DrawnCheck className="size-3 text-success" /> : busy && i === done ? <Spinner className="size-3" /> : i + 1}
          </span>
          <span className="min-w-0 flex-1">
            {i < done && <span className="sr-only">Done: </span>}
            {c}
          </span>
        </li>
      ))}
    </ol>
  )
}

/** A link out of Servera, in running text: to where a token is made, or a provider's docs. */
export function Ext({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="font-medium text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg">
      {children}
    </a>
  )
}

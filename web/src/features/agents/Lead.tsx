import type { ReactNode } from 'react'

/** What stands before a name (an agent's own mark, the terminal of a computer, a key), in one width. */
export function Lead({ children }: { children: ReactNode }) {
  return (
    <span aria-hidden className="flex w-6 shrink-0 justify-center text-fg-muted [&>svg]:size-5">
      {children}
    </span>
  )
}

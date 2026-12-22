import type { ReactNode } from 'react'

/** A name that is read whole: on a phone it takes another line rather than being cut. */
export function Whole({ children, title }: { children: ReactNode; title?: string }) {
  return (
    <span title={title} className="max-sm:whitespace-normal max-sm:[overflow-wrap:anywhere]">
      {children}
    </span>
  )
}

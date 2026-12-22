import type { ReactNode } from 'react'

/** A row's name in full, and at its end what goes with it; that goes under the name when both do not fit. */
export function NameLine({ name, value }: { name: string; value?: ReactNode }) {
  return (
    <span className="flex flex-wrap items-center gap-x-4 whitespace-normal">
      <span className="min-w-0 grow break-words">{name}</span>
      {value && <span className="min-w-0 font-normal break-words text-fg-muted">{value}</span>}
    </span>
  )
}

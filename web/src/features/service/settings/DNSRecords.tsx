import { CopyButton } from '@/components/ui/CopyButton'
import type { Domain } from '@/lib/types'
import { Host } from './Host'

/** A line across the columns, which are as wide as the longest type and name need. */
const line = 'col-span-full grid grid-cols-subgrid items-center border-t border-border py-1.5 first:border-t-0'

/** The records to make for a domain, each field ready to be taken to the form it goes into. */
export function DNSRecords({ records }: { records: NonNullable<Domain['records']> }) {
  return (
    <div role="table" aria-label="DNS records" className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 sm:grid-cols-[auto_auto_minmax(0,1fr)]">
      <div role="row" className={`${line} text-caption text-fg-subtle max-sm:hidden`}>
        <span role="columnheader">Type</span>
        <span role="columnheader">Name</span>
        <span role="columnheader">Value</span>
      </div>
      {records.map((r) => (
        <div role="row" key={r.type + r.value} className={`${line} text-body max-sm:nth-2:border-t-0`}>
          <span role="cell" className="text-fg-muted">
            {r.type}
          </span>
          <Field text={r.name} />
          <Field text={r.value} className="max-sm:col-start-2" />
        </div>
      ))}
    </div>
  )
}

function Field({ text, className }: { text: string; className?: string }) {
  return (
    <span role="cell" className={`flex min-w-0 items-center gap-0.5 ${className ?? ''}`}>
      <span className="min-w-0">
        <Host>{text}</Host>
      </span>
      {/* "this server's public IP" is not a value to paste. */}
      {!text.includes(' ') && <CopyButton value={text} label={`Copy ${text}`} />}
    </span>
  )
}

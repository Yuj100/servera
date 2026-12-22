import { Eye, EyeOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { Fact } from './Fact'
import { IconButton } from './ui/IconButton'
import { Skeleton } from './ui/Skeleton'

/** Of what a client asks for to reach a database or a bucket, one thing and its copy. `shown` is what stands there instead of it: a secret's dots, a name that breaks at its joints. */
export function Value({ name, text, shown = text, short, children }: { name: string; text: string; shown?: ReactNode; short?: boolean; children?: ReactNode }) {
  return (
    <Fact name={name} short={short} copy={text} end={children}>
      <span className="font-mono text-caption">{shown}</span>
    </Fact>
  )
}

/** Instead of a secret, until it is asked for. */
export const HIDDEN = '••••••••'

export function ShowButton({ shown, onChange }: { shown: boolean; onChange: (shown: boolean) => void }) {
  return (
    <IconButton size="sm" label={shown ? 'Hide' : 'Show'} aria-pressed={shown} onClick={() => onChange(!shown)}>
      {shown ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
    </IconButton>
  )
}

export function FactsWaiting({ widths }: { widths: string[] }) {
  return (
    <div role="status" aria-label="Loading" className="divide-y divide-border animate-appear">
      {widths.map((w, i) => (
        <div key={i} className="flex h-11 items-center gap-3">
          <span className="w-20 shrink-0">
            <Skeleton className="h-3 w-12" />
          </span>
          <Skeleton className={`h-3 max-w-full ${w}`} />
        </div>
      ))}
    </div>
  )
}

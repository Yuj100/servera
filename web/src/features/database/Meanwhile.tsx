import { ArrowRight } from 'lucide-react'
import { Button } from '@/components/ui/Button'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import type { Met } from './edits'

/** As many values as are read at a glance; the rest is counted. */
const SHOWN = 4

/** Changes that would go over somebody else's: what stands there now, what would, and which it is to be. */
export function Meanwhile({ met, onTheirs, onMine, className }: { met: Met[]; onTheirs: () => void; onMine: () => void; className?: string }) {
  const gone = met.filter((m) => m.gone)
  const values = met.flatMap((m) => m.values.map((v) => ({ ...v, row: Object.values(m.key).join(', ') })))
  const several = met.length > 1
  return (
    <div role="alert" className={cn('flex flex-col gap-3', className)}>
      <p className="font-semibold">{values.length > 0 ? 'Changed by somebody else meanwhile' : gone.length === 1 ? 'This row was deleted meanwhile' : `${pluralize(gone.length, 'row')} were deleted meanwhile`}</p>
      {values.length > 0 && (
        <ul className="flex flex-col gap-1.5">
          {values.slice(0, SHOWN).map((v) => (
            <li key={`${v.row} ${v.column}`} className="flex items-center gap-2">
              <span className="max-w-40 shrink-0 truncate text-fg-muted">{several ? `${v.row} · ${v.column}` : v.column}</span>
              <Value of={v.theirs} />
              <ArrowRight aria-label="to" className="size-3.5 shrink-0 text-fg-subtle" />
              <Value of={v.mine} mine />
            </li>
          ))}
          {values.length > SHOWN && <li className="text-fg-muted">and {values.length - SHOWN} more</li>}
          {gone.length > 0 && <li className="text-fg-muted">{pluralize(gone.length, 'row')} deleted meanwhile</li>}
        </ul>
      )}
      <span className="flex gap-2">
        {values.length > 0 && (
          <Button size="sm" onClick={onMine}>
            Use Mine
          </Button>
        )}
        <Button size="sm" onClick={onTheirs}>
          {values.length > 0 ? 'Keep Theirs' : 'Discard My Change'}
        </Button>
      </span>
    </div>
  )
}

const Value = ({ of, mine = false }: { of: string | null; mine?: boolean }) => <span className={cn('min-w-0 max-w-52 truncate', of === null || of === '' ? 'text-fg-subtle' : mine && 'text-change-fg')}>{of === null ? 'NULL' : of === '' ? 'empty' : of}</span>

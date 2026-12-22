import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Spinner } from '@/components/ui/Spinner'
import { isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { useFlash } from '@/lib/motion'
import { overlayOpen } from '@/lib/platform'
import { keys } from '@/lib/queries'
import type { DBChangedRow } from '@/lib/types'
import { changesPill } from '../project/changesPill'
import { allEdits, countEdits, keepTheirs, metBy, MOST, overwrite, type Edits, type Met, type TableEdits } from './edits'
import { isApply, type HeldEdits } from './held'
import { Meanwhile } from './Meanwhile'
import { Refused } from './Refused'

/**
 * The changes that wait, where the map says the same of its own (experience.md, "Changes"): how many,
 * and to apply or drop them. Each table's are one transaction: all of them, or none.
 */
export function HeldChanges({
  serviceId,
  envId,
  held,
  what,
  write,
  raised,
}: {
  serviceId: string
  envId: string
  held: HeldEdits
  /** What the changes are in. */
  what: 'table' | 'key'
  /** Writes the changes to one of them, all or none, and says how many they were. */
  write: (id: string, t: TableEdits) => Promise<number>
  /** The service has a bar of its own there. */
  raised: boolean
}) {
  const qc = useQueryClient()
  const { edits, now, change, applied, discard, undo } = held
  const n = allEdits(edits)
  const tables = Object.keys(edits)
  // Why these changes were refused: once one of them is another, it says nothing any more.
  const [refused, setRefused] = useState<{ edits: Edits; error: unknown; met?: { table: string; rows: Met[] } }>()
  const writing = useRef<{ table: string; t: TableEdits }>(undefined)
  const [said, flash] = useFlash()
  const apply = useMutation({
    meta: { silent: true },
    onMutate: () => Date.now(),
    mutationFn: async () => {
      let done = 0
      for (const [table, t] of Object.entries(now())) {
        if (countEdits(t) > MOST) throw new Error(`Apply at most ${MOST} changes to a ${what} at once${what === 'table' ? `: ${table.replace(/^public\./, '')} has ${countEdits(t)}` : ''}.`)
        writing.current = { table, t }
        done += await write(table, t)
        // Until its new values are here these stay: the old ones would show in between.
        const own = what === 'table' ? table : table.split(' ')[1]
        await qc.invalidateQueries({ queryKey: keys.database(serviceId, envId), predicate: (q) => q.queryKey.includes(own) })
        applied(table, t)
      }
      return done
    },
    onSuccess: () => flash(),
    onError: (error) => {
      const at = writing.current
      const rows = at && isApiError(error) && error.code === 'row_changed' ? metBy(at.t, (error.body as { rows: DBChangedRow[] }).rows) : []
      setRefused({ edits: now(), error, met: at && rows.length > 0 ? { table: at.table, rows } : undefined })
    },
    // Then what else a change may reach: other tables, the counts and the sizes.
    onSettled: (_done, _error, _none, began) => void qc.invalidateQueries({ queryKey: keys.database(serviceId, envId), predicate: (q) => q.state.dataUpdatedAt < began! }),
  })
  const { mutate, isPending, data: done = 0 } = apply

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Asked now: the press that comes here may have ended a change in a cell.
      if (overlayOpen() || allEdits(now()) === 0) return
      const typing = (e.target as HTMLElement | null)?.closest?.('textarea, input, .cm-editor')
      if (isApply(e)) {
        e.preventDefault()
        if (!isPending) mutate()
      } else if (e.key === 'z' && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && !typing && !isPending) {
        e.preventDefault()
        undo()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [now, isPending, mutate, undo])

  if (n === 0) {
    if (!said) return null
    // It answers where Apply was pressed.
    return (
      <div role="status" className={cn(changesPill, 'min-h-11 pr-5', raised && '-translate-y-14')}>
        <DrawnCheck className="mr-1 text-success" />
        <span className="font-semibold whitespace-nowrap">{pluralize(done, 'change')} applied</span>
      </div>
    )
  }
  const met = refused?.met
  const over = 'over absolute bottom-[calc(100%+8px)] left-1/2 w-max max-w-[min(560px,calc(100vw-2rem))] -translate-x-1/2 rounded-card bg-surface shadow-float animate-appear'
  const button = 'inline-flex h-8 shrink-0 items-center rounded-full px-3.5 text-body font-medium transition-colors disabled:opacity-60'
  return (
    <div role="status" className={cn(changesPill, raised && '-translate-y-14')}>
      {refused?.edits === edits &&
        !isPending &&
        (met ? (
          <Meanwhile
            met={met.rows}
            onTheirs={() => change(met.table, (t) => keepTheirs(t, met.rows))}
            onMine={() => {
              change(met.table, (t) => overwrite(t, met.rows))
              mutate()
            }}
            className={cn(over, 'p-4')}
          />
        ) : (
          <Refused error={refused.error} className={cn(over, 'px-4 py-3')} />
        ))}
      <span className="font-semibold whitespace-nowrap">
        {pluralize(n, 'change')}
        {tables.length > 1 && <span className="font-normal text-fg-muted"> in {tables.length} {what}s</span>}
      </span>
      {/* The keyboard stays with the rows; a value that is still being typed is kept by leaving it. */}
      <span className="ml-3 flex shrink-0 items-center gap-1" onMouseDown={(e) => !document.activeElement?.matches('textarea, input') && e.preventDefault()}>
        <button
          type="button"
          disabled={isPending}
          onClick={() => {
            discard()
            toast('Changes discarded', { action: { label: 'Put Back', onClick: () => void undo() } })
          }}
          className={cn(button, 'text-fg-muted hover:bg-surface-3/60 hover:text-fg')}
        >
          Discard
        </button>
        <button type="button" disabled={isPending} aria-busy={isPending} onClick={() => mutate()} className={cn(button, 'gap-1.5 bg-change font-semibold text-white hover:opacity-90')}>
          {isPending && <Spinner className="size-3.5" />}
          Apply
        </button>
      </span>
    </div>
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Spinner } from '@/components/ui/Spinner'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { overlayOpen } from '@/lib/platform'
import { keys } from '@/lib/queries'
import { changesPill } from '../project/changesPill'
import { allEdits, countEdits, MOST, toChanges, type Edits } from './edits'
import { isApply, type HeldEdits } from './held'
import { Refused } from './Refused'

/**
 * The changes that wait, where the map says the same of its own (experience.md, "Changes"): how many,
 * and to apply or drop them. Each table's are one transaction: all of them, or none.
 */
export function HeldChanges({ serviceId, envId, held, raised }: { serviceId: string; envId: string; held: HeldEdits; /** The service has a bar of its own there. */ raised: boolean }) {
  const qc = useQueryClient()
  const { edits, now, applied, discard, undo } = held
  const n = allEdits(edits)
  const tables = Object.keys(edits)
  // Why these changes were refused: once one of them is another, it says nothing any more.
  const [refused, setRefused] = useState<{ edits: Edits; error: unknown }>()
  const apply = useMutation({
    meta: { silent: true },
    mutationFn: async () => {
      let done = 0
      for (const [table, t] of Object.entries(now())) {
        if (countEdits(t) > MOST) throw new Error(`Apply at most ${MOST} changes to a table at once: ${table.replace(/^public\./, '')} has ${countEdits(t)}.`)
        done += (await api.dbApplyRows(serviceId, envId, table, toChanges(t))).applied
        applied(table)
      }
      return done
    },
    onSuccess: (done) => toast.success(done === 1 ? '1 change applied' : `${pluralize(done, 'change')} applied`),
    onError: (error) => setRefused({ edits: now(), error }),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) }),
  })
  const { mutate, isPending } = apply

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

  if (n === 0) return null
  const button = 'inline-flex h-8 shrink-0 items-center rounded-full px-3.5 text-body font-medium transition-colors disabled:opacity-60'
  return (
    <div role="status" className={cn(changesPill, raised && '-translate-y-14')}>
      {refused?.edits === edits && !isPending && (
        <Refused error={refused.error} className="over absolute bottom-[calc(100%+8px)] left-1/2 w-max max-w-[min(560px,calc(100vw-2rem))] -translate-x-1/2 rounded-card bg-surface px-4 py-3 shadow-float animate-appear" />
      )}
      <span className="font-semibold whitespace-nowrap">
        {pluralize(n, 'change')}
        {tables.length > 1 && <span className="font-normal text-fg-muted"> in {tables.length} tables</span>}
      </span>
      <span className="ml-3 flex shrink-0 items-center gap-1">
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

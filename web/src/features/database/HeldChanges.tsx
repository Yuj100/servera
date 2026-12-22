import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { toast } from 'sonner'
import { Spinner } from '@/components/ui/Spinner'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { overlayOpen } from '@/lib/platform'
import { keys } from '@/lib/queries'
import { changesPill } from '../project/changesPill'
import { allEdits, countEdits, toChanges } from './edits'
import type { HeldEdits } from './held'
import { readProblem } from './problem'

/** The server takes this many changes in one transaction. */
const MOST = 500

/**
 * The changes that wait, where the map says the same of its own (experience.md, "Changes"): how many,
 * and to apply or drop them. Each table's are one transaction: all of them, or none.
 */
export function HeldChanges({ serviceId, envId, held, raised }: { serviceId: string; envId: string; held: HeldEdits; /** The service has a bar of its own there. */ raised: boolean }) {
  const qc = useQueryClient()
  const { edits, applied, discard, undo } = held
  const n = allEdits(edits)
  const tables = Object.keys(edits)
  const apply = useMutation({
    meta: { silent: true },
    mutationFn: async () => {
      let done = 0
      for (const [table, t] of Object.entries(edits)) {
        if (countEdits(t) > MOST) throw new Error(`Apply at most ${MOST} changes to a table at once: ${table.replace(/^public\./, '')} has ${countEdits(t)}.`)
        done += (await api.dbApplyRows(serviceId, envId, table, toChanges(t))).applied
        applied(table)
      }
      return done
    },
    onSuccess: (done) => toast.success(done === 1 ? '1 change applied' : `${pluralize(done, 'change')} applied`),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) }),
  })
  const { mutate, isPending } = apply

  useEffect(() => {
    if (n === 0) return
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || overlayOpen()) return
      const typing = (e.target as HTMLElement | null)?.closest?.('textarea, input, .cm-editor')
      if (e.key === 's') {
        e.preventDefault()
        if (!isPending) mutate()
      } else if (e.key === 'z' && !typing && !isPending) {
        e.preventDefault()
        undo()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [n, isPending, mutate, undo])

  if (n === 0) return null
  const button = 'inline-flex h-8 shrink-0 items-center rounded-full px-3.5 text-body font-medium transition-colors disabled:opacity-60'
  const refused = apply.isError && !isPending ? readProblem(errorMessage(apply.error)) : undefined
  return (
    <div role="status" className={cn(changesPill, raised && '-translate-y-14')}>
      {refused && (
        <p className="over absolute bottom-[calc(100%+8px)] left-1/2 w-max max-w-[min(560px,calc(100vw-2rem))] -translate-x-1/2 rounded-card bg-surface px-4 py-3 text-caption break-words shadow-float animate-appear">
          <span className="text-danger">{refused.text}</span>
          {refused.more && <span className="block whitespace-pre-line text-fg-muted">{refused.more}</span>}
        </p>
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
            apply.reset()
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

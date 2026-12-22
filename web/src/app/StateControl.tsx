import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRouter } from '@tanstack/react-router'
import { useState } from 'react'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { needGroups, needPath, stateWord, type NeedGroup } from '@/lib/needs'
import { keys, useNeeds } from '@/lib/queries'
import type { Need, NeedsList } from '@/lib/types'

/**
 * How everything is, in a dot and a few words, at the end of every page's bar (experience.md, "The
 * state control"). It opens the one list of what needs a person, or what makes "All fine" true.
 */
export function StateControl({ projectId, className }: { projectId?: string; className?: string }) {
  const needs = useNeeds()
  const [open, setOpen] = useState(false)
  const word = stateWord(needs.data, needs.isError)
  const calm = word.tone === 'success'
  return (
    <PopoverRoot
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (o) void needs.refetch()
      }}
    >
      <PopoverTrigger
        aria-label={needs.isPending ? 'Checking how things are' : `${word.label}. Show the list`}
        className={cn(
          'flex h-9 min-w-9 shrink-0 items-center justify-center gap-2 rounded-full px-2.5 text-body font-medium transition-colors hover:bg-surface-2 data-[state=open]:bg-surface-2 sm:h-8 sm:px-3',
          calm ? 'text-fg-muted hover:text-fg data-[state=open]:text-fg' : 'text-fg',
          className,
        )}
      >
        <StatusDot info={word} className="transition-colors" />
        {/* On a phone the dot says that all is well; a number says how many need someone. */}
        {!needs.isPending && (
          <span key={word.label} className="whitespace-nowrap tabular-nums animate-label-in">
            {word.tone === 'danger' || word.tone === 'warning' ? (
              <>
                <span className="sm:hidden">{needs.data?.count}</span>
                <span className="hidden sm:inline">{word.label}</span>
              </>
            ) : (
              <span className="hidden sm:inline">{word.label}</span>
            )}
          </span>
        )}
      </PopoverTrigger>
      <PopoverContent align="end" focusPanel className="flex max-h-[min(560px,calc(100dvh-5rem))] w-[440px] flex-col">
        <h2 className="sr-only">{word.label}</h2>
        {needs.data && !needs.isError ? (
          <List list={needs.data} projectId={projectId} onLeave={() => setOpen(false)} />
        ) : (
          <div className="px-5 py-6 text-center">
            <p className="text-lead font-semibold">{word.label}</p>
            <p className="mt-1 text-body text-fg-muted">Servera did not answer. Your apps may be fine; this page cannot tell.</p>
            <Button size="sm" className="mt-4" loading={needs.isFetching} onClick={() => void needs.refetch()}>
              Try Again
            </Button>
          </div>
        )}
      </PopoverContent>
    </PopoverRoot>
  )
}

function List({ list, projectId, onLeave }: { list: NeedsList; projectId?: string; onLeave: () => void }) {
  const groups = needGroups(list.rows, projectId)
  return (
    <>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 pb-2">
        {list.state !== 'needs' && <Facts list={list} />}
        {groups.map((g) => (
          <Group key={g.rank} group={g} onLeave={onLeave} />
        ))}
      </div>
      {list.checkedAt && (
        <p className="border-t border-border px-5 py-2.5 text-caption text-fg-subtle tabular-nums">Checked {relativeTime(list.checkedAt)}</p>
      )}
    </>
  )
}

/** What makes "All fine" true, each with when it was last seen when that was too long ago. */
function Facts({ list }: { list: NeedsList }) {
  return (
    <section className="pt-5 pb-3">
      <h3 className="text-title font-semibold tracking-[-0.01em]">{stateWord(list, false).label}</h3>
      <ul className="mt-3 flex flex-col gap-2.5">
        {list.facts.map((f) => (
          <li key={f.id} className="flex items-start gap-2.5 text-body">
            {f.fresh ? (
              <DrawnCheck className="mt-0.5 size-4 shrink-0 text-success" />
            ) : (
              <span aria-hidden className="mx-1 mt-[7px] size-2 shrink-0 rounded-full bg-fg-subtle" />
            )}
            <span className={cn('min-w-0 flex-1', !f.fresh && 'text-fg-muted')}>
              {f.text}
              {!f.fresh && <span className="text-fg-subtle"> · last seen {relativeTime(f.at)}</span>}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Ideas after the first three wait behind a row: what needs someone is what the list is for. */
const FIRST_IDEAS = 3

function Group({ group, onLeave }: { group: NeedGroup; onLeave: () => void }) {
  const [all, setAll] = useState(false)
  const rows = group.rank === 'idea' && !all ? group.rows.slice(0, FIRST_IDEAS) : group.rows
  const hidden = group.rows.length - rows.length
  return (
    <section className="border-t border-border pt-4 pb-1 first:border-t-0">
      <h3 className="text-caption font-medium text-fg-subtle">{group.label}</h3>
      <ul className="mt-1 divide-y divide-border">
        {rows.map((r) => (
          <Row key={r.id} row={r} onLeave={onLeave} />
        ))}
      </ul>
      {hidden > 0 && (
        <button type="button" onClick={() => setAll(true)} className="mb-2 h-8 text-caption font-medium text-fg-muted transition-colors hover:text-fg">
          Show {hidden} More
        </button>
      )}
    </section>
  )
}

const dots: Record<Need['rank'], string> = { broken: 'bg-danger', waiting: 'bg-warning', idea: 'bg-fg-subtle' }

function Row({ row, onLeave }: { row: Need; onLeave: () => void }) {
  const router = useRouter()
  const qc = useQueryClient()
  const snooze = useMutation({
    mutationFn: () => api.snoozeNeed(row.id),
    onSuccess: (list) => qc.setQueryData(keys.needs, list),
  })
  const path = needPath(row)
  const since = row.rank === 'idea' ? null : relativeTime(row.since)
  return (
    <li className="flex items-start gap-3 py-3">
      <span aria-hidden className={cn('mt-[6px] size-2 shrink-0 rounded-full', dots[row.rank])} />
      <div className="min-w-0 flex-1">
        <p className="text-body font-medium break-words">{row.title}</p>
        {row.detail && <p className="mt-0.5 text-body break-words text-fg-muted">{row.detail}</p>}
        {(row.where || since) && <p className="mt-0.5 text-caption text-fg-subtle tabular-nums">{[row.where, since].filter(Boolean).join(' · ')}</p>}
      </div>
      <div className="flex shrink-0 flex-col items-end gap-1.5">
        <a
          href={path}
          onClick={(e) => {
            if (e.metaKey || e.ctrlKey || e.shiftKey) return
            e.preventDefault()
            onLeave()
            router.history.push(path)
          }}
          className="inline-flex h-7 items-center rounded-lg bg-surface-2 px-3 text-body font-medium whitespace-nowrap transition-colors hover:bg-surface-3"
        >
          {row.action.label}
        </a>
        {row.snoozable && (
          <button
            type="button"
            disabled={snooze.isPending}
            onClick={() => snooze.mutate()}
            title="Hide this for 30 days"
            className="px-3 text-caption text-fg-subtle transition-colors hover:text-fg disabled:opacity-50"
          >
            Not Now
          </button>
        )}
      </div>
    </li>
  )
}

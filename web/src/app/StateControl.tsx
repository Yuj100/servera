import { onlineManager, useMutation, useQueryClient } from '@tanstack/react-query'
import { useRouter } from '@tanstack/react-router'
import { useId, useState, useSyncExternalStore, type KeyboardEvent } from 'react'
import { StatusDot } from '@/components/ui/StatusDot'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { useAway } from '@/lib/answers'
import { api } from '@/lib/api'
import { whyUnread } from '@/lib/away'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { needPath, needTitle, needWhere, proof, quietLine, stateWord, suggestion, troubles } from '@/lib/needs'
import { keys, useNeeds } from '@/lib/queries'
import type { Need, NeedFact, NeedsList } from '@/lib/types'
import { cutRow } from './cutRow'

/**
 * How everything is, in a dot and a few words, at the end of every page's bar (experience.md, "The
 * state control"). It opens the one list of what needs a person, or what makes "All fine" true.
 */
export function StateControl({ projectId, className }: { projectId?: string; className?: string }) {
  const needs = useNeeds()
  const [open, setOpen] = useState(false)
  // Asked again after a failure, it is not new: it stays failed until something answers. Without a network
  // nobody is asked, and what was true before proves nothing.
  const online = useSyncExternalStore(onlineManager.subscribe, () => onlineManager.isOnline())
  // The rest of the page may have noticed first.
  const away = useAway()
  const failed = !online || away || needs.isError || (needs.isPending && needs.errorUpdateCount > 0)
  const pending = needs.isPending && !failed
  const word = stateWord(needs.data, failed)
  const trouble = word.tone === 'danger' || word.tone === 'warning'
  return (
    <PopoverRoot
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (o) void needs.refetch()
      }}
    >
      {/* The word is read out when it changes. */}
      {!pending && (
        <span role="status" className="sr-only">
          {word.label}
        </span>
      )}
      <PopoverTrigger
        aria-label={pending ? 'Checking how things are' : `${word.label}. Show the list`}
        className={cn(
          'touch flex h-9 min-w-9 shrink-0 items-center justify-center gap-1.5 rounded-full px-2 text-body font-medium transition-colors hover:bg-surface-2 data-[state=open]:bg-surface-2 sm:h-8 sm:gap-2 sm:px-3 md:max-lg:px-2',
          trouble ? 'text-fg' : 'text-fg-muted hover:text-fg data-[state=open]:text-fg',
          className,
        )}
      >
        <StatusDot info={{ ...word, busy: pending }} className="transition-colors" />
        {pending ? (
          // The room its word will take, so that nothing beside it moves.
          <span aria-hidden className={cn('invisible whitespace-nowrap', roomy)}>
            All fine
          </span>
        ) : (
          <span key={word.label} className={cn('whitespace-nowrap tabular-nums animate-label-in', !trouble && !failed && roomy)}>
            {/* Without room the dot says that all is well, and a number how many need someone; that nobody can say has its words everywhere. */}
            {trouble && <span className="sm:hidden md:max-lg:inline">{needs.data?.count}</span>}
            <span className={failed ? undefined : roomy}>{word.label}</span>
          </span>
        )}
      </PopoverTrigger>
      <PopoverContent align="end" focusPanel label={word.label} onKeyDown={steer} className="flex max-h-[min(560px,var(--radix-popover-content-available-height))]! w-[460px] flex-col">
        {failed ? (
          <div className="flex min-h-[52px] items-center justify-between gap-4 py-2.5 pr-3 pl-5">
            <p className="text-body">{online ? (needs.error ? whyUnread(needs.error) : 'Servera did not answer') : 'This device is offline'}</p>
            {online && (
              <Button size="sm" loading={needs.isFetching} onClick={() => void needs.refetch()}>
                Try Again
              </Button>
            )}
          </div>
        ) : needs.data ? (
          <List list={needs.data} projectId={projectId} onLeave={() => setOpen(false)} />
        ) : (
          <p className="px-5 py-4 text-body text-fg-muted">Checking…</p>
        )}
      </PopoverContent>
    </PopoverRoot>
  )
}

/** On a phone there is no room for the word, nor between the places and the edge of a tablet held upright: the name of what is open is the last to give way. */
const roomy = 'hidden sm:inline md:max-lg:hidden'

function List({ list, projectId, onLeave }: { list: NeedsList; projectId?: string; onLeave: () => void }) {
  const qc = useQueryClient()
  // What was put aside is not answered with the next one: that waits until the list is opened again.
  const [aside, setAside] = useState(false)
  const snooze = useMutation({
    mutationFn: (id: string) => api.snoozeNeed(id),
    onSuccess: (next) => {
      setAside(true)
      qc.setQueryData(keys.needs, next)
    },
  })
  const row = (need: Need) => (
    <Row key={need.id} need={need} projectId={projectId} onLeave={onLeave} onAside={need.snoozable ? () => snooze.mutate(need.id) : undefined} waiting={snooze.isPending} />
  )
  if (list.state === 'needs') {
    return (
      <ul ref={cutRow} className="fade-below relative min-h-0 flex-1 overflow-y-auto overscroll-contain p-1.5">
        {troubles(list, projectId).map(row)}
      </ul>
    )
  }
  const facts = proof(list)
  const idea = aside ? undefined : suggestion(list)
  return (
    <div className="overflow-y-auto p-1.5">
      <ul className="py-1.5">
        {facts.map((f) => (
          <Fact key={f.id} fact={f} />
        ))}
        {facts.length === 0 && <li className="px-3.5 py-1.5 text-body text-fg-muted">{list.state === 'fine' ? 'Nothing runs here yet' : 'Nothing was checked yet'}</li>}
      </ul>
      {idea && <ul className="border-t border-border pt-1.5">{row(idea)}</ul>}
    </div>
  )
}

/** What was checked. One that is too old proves nothing: it has no check, and says when it was last seen. */
function Fact({ fact }: { fact: NeedFact }) {
  return (
    <li className={cn('flex gap-3 px-3.5 py-1.5 text-body', !fact.fresh && 'text-fg-muted')}>
      <span className="flex h-[1.5em] w-4 shrink-0 items-center justify-center">
        {fact.fresh ? <DrawnCheck className="size-4 text-success" /> : <span className="size-2 rounded-full bg-fg-subtle" />}
      </span>
      <span className="min-w-0">
        {fact.text}
        {!fact.fresh && `, last seen ${relativeTime(fact.at)}`}
      </span>
    </li>
  )
}

const dots: Record<Need['rank'], string | undefined> = { broken: 'bg-danger', waiting: 'bg-warning', idea: undefined }

/** One sentence and why, all of it the way to where it is mended. What is only worth doing stays as calm as the facts above it: a line, and why when pointed at. */
function Row({ need, projectId, onLeave, onAside, waiting }: { need: Need; projectId?: string; onLeave: () => void; onAside?: () => void; waiting: boolean }) {
  const router = useRouter()
  const path = needPath(need)
  const idea = need.rank === 'idea'
  const about = useId()
  const quiet = !idea && quietLine(need, projectId)
  const where = idea && needWhere(need, projectId)
  return (
    <li className={cn('relative flex gap-3 rounded-control px-3.5 transition-colors hover:bg-surface-2', idea ? 'py-2' : 'py-2.5')}>
      <span aria-hidden className="flex h-[1.5em] w-4 shrink-0 items-center justify-center text-body">
        <span className={cn('size-2 rounded-full', dots[need.rank])} />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-4 text-body">
          <span className="min-w-0 break-words">
            <a
              href={path}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey) return
                e.preventDefault()
                if (e.detail > 1) return
                onLeave()
                // A page outside the bar has no other way back here.
                router.history.push(path, { inside: true })
              }}
              aria-describedby={quiet || where ? about : undefined}
              title={idea ? need.detail : undefined}
              className={cn('outline-none after:absolute after:inset-0 after:rounded-control focus-visible:after:shadow-[inset_0_0_0_2px_var(--ring)]', !idea && 'font-medium')}
            >
              {needTitle(need)}
            </a>
            {where && (
              <span id={about} className="ml-2 text-fg-subtle">
                {where}
              </span>
            )}
          </span>
          {onAside ? (
            <button
              type="button"
              disabled={waiting}
              onClick={onAside}
              title="Hides this for 30 days"
              className="relative shrink-0 rounded-xs text-fg-subtle transition-colors hover:text-fg disabled:opacity-50"
            >
              Not Now
            </button>
          ) : (
            <span className="shrink-0 text-caption whitespace-nowrap text-fg-subtle tabular-nums">{relativeTime(need.since)}</span>
          )}
        </div>
        {quiet && (
          <p id={about} className="text-caption leading-relaxed break-words text-fg-muted">
            {quiet}
          </p>
        )}
      </div>
    </li>
  )
}

/** The arrows go from row to row. */
function steer(e: KeyboardEvent<HTMLElement>) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  e.preventDefault()
  const rows = [...e.currentTarget.querySelectorAll('a')]
  const at = rows.indexOf(document.activeElement as HTMLAnchorElement)
  rows[Math.max(0, Math.min(rows.length - 1, at + (e.key === 'ArrowDown' ? 1 : -1)))]?.focus()
}

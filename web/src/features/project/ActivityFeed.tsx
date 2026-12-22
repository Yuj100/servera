import { useInfiniteQuery } from '@tanstack/react-query'
import { Link, type LinkProps } from '@tanstack/react-router'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { ActionRow, EmptyRow, Group } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { settingLabel, settingValue } from '@/lib/changes'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { UUID } from '@/lib/types'
import { Unfold } from '../observability/Unfold'
import { useNow } from '../observability/useNow'
import { type Happening, happening, listed } from './activity'

/** As many as the server tells at a time. */
const PAGE = 30
/** How many stand there, and how many more come with each press. */
const FIRST = 5
const MORE = 15

/** What changed in the environment and who changed it, newest first (experience.md, "Health"). */
export function ActivityFeed({ projectId, envId, names }: { projectId: UUID; envId: UUID; names: Map<UUID, string> }) {
  const [shown, setShown] = useState(FIRST)
  const now = useNow()
  const q = useInfiniteQuery({
    queryKey: keys.activity(projectId, envId),
    queryFn: ({ pageParam }) => api.activity(projectId, envId, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: ({ entries }) => (entries.length < PAGE ? undefined : entries.at(-1)!.at),
  })
  const all = useMemo(() => q.data?.pages.flatMap((p) => p.entries.flatMap((e) => happening(e, names) ?? [])) ?? [], [q.data, names])
  const more = () => {
    setShown(shown + MORE)
    if (shown + MORE > all.length && q.hasNextPage) void q.fetchNextPage()
  }
  if (q.isPending) {
    return (
      <div>
        <div className="h-[42px]" />
        <SkeletonRows rows={FIRST} />
      </div>
    )
  }
  // Before anything has happened there is nothing to tell.
  if (q.data && all.length === 0 && !q.hasNextPage) return null
  return (
    <Group title="Activity">
      {q.isError && !q.data && (
        <EmptyRow
          action={
            <Button size="sm" onClick={() => void q.refetch()}>
              Try Again
            </Button>
          }
        >
          Servera did not answer
        </EmptyRow>
      )}
      {all.slice(0, shown).map((h) => (
        <Line key={h.id} h={h} now={now} at={(service, deployment) => ({ to: '/projects/$projectId', params: { projectId }, search: { env: envId, service, tab: 'deployments', deployment } })} />
      ))}
      {(all.length > shown || q.hasNextPage) && (
        <ActionRow icon={<ChevronDown />} onPress={more} disabled={q.isFetchingNextPage}>
          Show More
        </ActionRow>
      )}
    </Group>
  )
}

const press = 'flex min-h-[52px] w-full items-center gap-4 px-5 py-2.5 text-left text-body transition-colors hover:bg-surface-2/70 focus-visible:-outline-offset-2'

/** One thing that happened. A deployment leads to its page; changes deployed together open in their place. */
function Line({ h, now, at }: { h: Happening; now: number; at: (service: UUID, deployment: UUID) => LinkProps }) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const told = h.changes?.filter((c) => c.settings.length + c.variables.length + c.shared.length > 0) ?? []
  // A set with one service and nothing to tell about it is that deployment.
  const [only] = h.changes ?? []
  const one = h.deployment ?? (h.changes?.length === 1 && told.length === 0 && only.deployment ? { id: only.deployment, serviceId: only.serviceId } : undefined)
  const when = h.doing ?? relativeTime(h.at, now)
  const tone = h.doing ? 'text-warning' : 'text-fg-muted'
  const body = (
    <>
      <span className="grid min-w-0 flex-1 gap-x-6 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <span className="flex min-w-0 gap-2">
          <span className="font-medium max-sm:line-clamp-2 sm:truncate">{h.title}</span>
          {h.dropped && <span className="shrink-0 text-fg-muted">{h.dropped}</span>}
        </span>
        <span className="flex min-w-0 text-fg-muted max-sm:mt-0.5 max-sm:text-caption">
          <span className="truncate">{[listed(h.services), h.who].filter(Boolean).join(' · ')}</span>
          <span className={cn('shrink-0 sm:hidden', tone)}>
            <span className="whitespace-pre text-fg-muted"> · </span>
            {when}
          </span>
        </span>
        {h.problem && <span className="mt-0.5 line-clamp-2 text-caption break-words text-danger sm:col-span-2">{h.problem}</span>}
      </span>
      <span className={cn('w-28 shrink-0 text-right tabular-nums max-sm:hidden', tone)}>{when}</span>
    </>
  )
  if (one) {
    return (
      <Link {...at(one.serviceId, one.id)} className={press}>
        {body}
        <ChevronRight aria-hidden className="-mr-1 size-4 shrink-0 text-fg-subtle" />
      </Link>
    )
  }
  return (
    <div>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)} className={press}>
        {body}
        <ChevronDown aria-hidden className={cn('-mr-1 size-4 shrink-0 text-fg-subtle transition-transform duration-surface', open && 'rotate-180')} />
      </button>
      <Unfold open={open} id={id}>
        <div className="flex flex-col gap-4 px-5 pt-1 pb-5">
          {h.changes?.map((c) => (
            <Changes key={c.serviceId} of={c} to={c.deployment ? at(c.serviceId, c.deployment) : undefined} />
          ))}
        </div>
      </Unfold>
    </div>
  )
}

/** What changed in one service, and the way to the deployment that brought it. */
function Changes({ of: c, to }: { of: NonNullable<Happening['changes']>[number]; to?: LinkProps }) {
  const rows: Array<[string, string]> = [
    ...c.settings.map(({ path, from, to }): [string, string] => {
      const [a, b] = [settingValue(path, from), settingValue(path, to)]
      return [settingLabel(path), a === null ? (b ?? 'Not set') : `${a} → ${b ?? 'Not set'}`]
    }),
    ...c.variables.map((v): [string, string] => [v.key, SAYS[v.change]]),
    ...c.shared.map((v): [string, string] => [v.key, `${SAYS[v.change]}, shared`]),
  ]
  return (
    <section className="min-w-0 text-caption">
      {to ? (
        <Link {...to} className="inline-flex max-w-full items-center gap-0.5 rounded-xs font-medium">
          <span className="truncate">{c.name}</span>
          <ChevronRight aria-hidden className="size-3.5 shrink-0 text-fg-subtle" />
        </Link>
      ) : (
        <p className="truncate font-medium">{c.name}</p>
      )}
      {rows.length > 0 && (
        <dl className="mt-1 grid gap-x-6 gap-y-1 sm:grid-cols-[minmax(0,13rem)_minmax(0,1fr)]">
          {rows.map(([name, value], i) => (
            <div key={i} className="contents">
              <dt className="truncate text-fg-muted">{name}</dt>
              <dd className="min-w-0 break-words max-sm:mb-1">{value}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}

const SAYS = { added: 'Added', edited: 'Changed', removed: 'Removed' }

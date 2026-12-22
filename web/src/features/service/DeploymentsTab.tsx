import { useInfiniteQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useRef, useState, type ReactNode } from 'react'
import { Page } from '@/components/Page'
import { Dot, EmptyRow, Group, Row, ShowMore } from '@/components/Pane'
import { Unread } from '@/components/Unread'
import { Button } from '@/components/ui/Button'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, dayTime, relativeTime, stopwatch } from '@/lib/format'
import { useMediaQuery } from '@/lib/mediaQuery'
import { scrolling } from '@/lib/motion'
import { keys, useDeployments } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import { isInProgress } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useRunning } from '@/lib/useNow'
import { brokenNow, canGoAnyway, imageOf, problemOf, reasonOf, runningSince, titleOf, waitsFor, wasStopped, whoOf, wordOf } from './deployment'
import { useDeploymentActions } from './deploymentActions'
import type { ServiceContext } from './ServicePage'
import { usePeople } from './usePeople'

/** How many the list reads at first, and again every few seconds. */
const FIRST = 30
/** How many more come with each press, as many as the server gives at a time. */
const PAGE = 100
const DAY = 86_400_000

/** Every deployment of the service, newest first: what was deployed, and when (experience.md, "Deployments"). */
export function DeploymentsTab({ ctx, onOpen }: { ctx: ServiceContext; onOpen: (id: string) => void }) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  const page = useRef<HTMLDivElement>(null)
  const navigate = useNavigate()
  const list = useDeployments(service.id, envId)
  const failure = useFailure(list)
  const [all, setAll] = useState(false)
  // Its first page has the newest too, so that none is lost between it and the list above while new ones come.
  const older = useInfiniteQuery({
    queryKey: keys.pastDeployments(service.id, envId),
    queryFn: ({ pageParam }) => api.deployments(service.id, envId, PAGE, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.length < PAGE ? undefined : last.at(-1)!.id),
    enabled: all,
    staleTime: Infinity,
  })
  const rows = useMemo(() => {
    const newest = list.data ?? []
    const known = new Set(newest.map((d) => d.id))
    return [...newest, ...(older.data?.pages.flat() ?? []).filter((d) => !known.has(d.id))]
  }, [list.data, older.data])
  // What came while the page was open rises into its place; what was there when it opened does not.
  const [there, setThere] = useState<Set<string> | null>(null)
  if (!there && list.data) setThere(new Set(list.data.map((d) => d.id)))
  const now = useRunning(rows.some((d) => isInProgress(d.status)) ? 1000 : 30_000)
  // The same image or commit again, by another person or in another way: that tells the rows apart.
  const told = useMemo(() => {
    const by = (d: Deployment) => d.triggeredBy ?? undefined // whose name may still be on its way
    const ways = new Map<string, Set<string>>()
    for (const d of rows) ways.set(titleOf(d, by(d), rows), (ways.get(titleOf(d, by(d), rows)) ?? new Set()).add(whoOf(d, by(d))))
    return (d: Deployment) => ways.get(titleOf(d, by(d), rows))!.size > 1
  }, [rows])
  // Of several from one day long past only the clock tells which was which.
  const crowded = useMemo(() => {
    const days = new Map<string, number>()
    for (const d of rows) if (now - Date.parse(d.createdAt) > DAY) days.set(relativeTime(d.createdAt, now), (days.get(relativeTime(d.createdAt, now)) ?? 0) + 1)
    return (d: Deployment) => (days.get(relativeTime(d.createdAt, now)) ?? 0) > 1
  }, [rows, now])
  const person = usePeople(ctx.projectId, rows)
  const actions = useDeploymentActions(ctx, () => page.current?.scrollTo({ top: 0, behavior: scrolling() }))
  const lastTime = useRowsLastTime(`deployments.${service.id}`, list.data && Math.max(1, rows.length))

  if (failure) return <PageError page error={failure} onRetry={() => list.refetch()} />
  if (!list.data) {
    return (
      <Page>
        <SkeletonRows rows={lastTime} />
      </Page>
    )
  }

  const live = rows.find((d) => d.status === 'active' || d.status === 'crashed') ?? rows[0]
  // Once its change was put back, a failure is past without another deployment.
  const { state } = ctx.node
  const last = brokenNow(rows)
  const broken = last?.status === 'skipped' || state?.is === 'down' || state?.lastFailed ? last : undefined
  return (
    <Page ref={page}>
      <Group>
        {rows.length === 0 &&
          (config.source.type ? (
            <EmptyRow
              action={
                actions.canDeploy && (
                  <Button size="sm" variant="primary" loading={actions.pending.latest} onClick={actions.latest}>
                    Deploy
                  </Button>
                )
              }
            >
              Not deployed yet
            </EmptyRow>
          ) : (
            <EmptyRow
              action={
                actions.canDeploy && (
                  <Button
                    size="sm"
                    variant="primary"
                    onClick={() => void navigate({ to: '/projects/$projectId', params: { projectId: ctx.projectId }, search: (prev) => ({ ...prev, tab: 'settings', section: 'source' }) })}
                  >
                    Choose Source
                  </Button>
                )
              }
            >
              Nothing to deploy yet
            </EmptyRow>
          ))}
        {rows.map((d) => (
          <DeploymentRow
            key={d.id}
            d={d}
            title={titleOf(d, person(d), rows)}
            who={told(d) ? whoOf(d, person(d)) : undefined}
            broken={d === broken}
            when={crowded(d) ? dayTime(d.createdAt) : relativeTime(d.createdAt, now)}
            now={now}
            fresh={!!there && !there.has(d.id) && Date.parse(d.createdAt) > now - 60_000}
            menu={actions.items(d, { newest: d === live, anyway: canGoAnyway(d, rows) })}
            onOpen={() => onOpen(d.id)}
          />
        ))}
        {older.isError ? (
          <Unread title="Older deployments" error={older.error} onRetry={older.data ? older.fetchNextPage : older.refetch} />
        ) : (
          (older.data ? older.hasNextPage : list.data.length === FIRST) && (
            <ShowMore older onPress={() => (all ? void older.fetchNextPage() : setAll(true))} busy={older.isFetching} />
          )
        )}
      </Group>
      {actions.dialogs}
    </Page>
  )
}

interface RowProps {
  d: Deployment
  title: string
  who: string | undefined
  /** It failed, and nothing has mended that yet. */
  broken: boolean
  when: string
  now: number
  fresh: boolean
  menu: ReactNode
  onOpen: () => void
}

function DeploymentRow({ d, title, who, broken, when: at, now, fresh, menu, onOpen }: RowProps) {
  const phone = useMediaQuery('(max-width: 639px)')
  const reason = reasonOf(d)
  const tone = !broken ? undefined : problemOf(d)?.held ? 'warning' : 'danger'
  // Why it failed, what it waits for, or else who made it.
  const said = reason ?? ((isInProgress(d.status) && waitsFor(d)) || who)
  const when = <When d={d} at={at} now={now} failed={!!reason} />
  return (
    <div className={cn(fresh && 'animate-expand')}>
      <Row
        lead={<Mark d={d} tone={tone} />}
        title={<span title={d.changeMessage ? undefined : imageOf(d) || undefined}>{title}</span>}
        note={
          phone ? (
            <>
              <span className="block text-fg-muted">{when}</span>
              {said && <span className="mt-0.5 block">{said}</span>}
            </>
          ) : (
            said
          )
        }
        tone={tone}
        value={phone ? undefined : when}
        menu={menu}
        menuLabel={`More for ${title}`}
        onPress={onOpen}
      />
    </div>
  )
}

/** Only what is not simply past has a dot; the place of the dot stays, so the titles stand in one line. */
function Mark({ d, tone }: { d: Deployment; tone?: 'danger' | 'warning' }) {
  if (d.status === 'active') return <Dot tone="success" className="is-now" />
  if (isInProgress(d.status)) return <Dot tone="warning" className="is-now animate-pulse-dot" />
  if (tone) return <Dot tone={tone} label={tone === 'danger' ? 'Failed' : 'Held back'} />
  return <span className="size-2" />
}

/** "Live · 48 min ago", "Building · 0:42": when it was deployed, after its word where the word says something. */
function When({ d, at, now, failed }: { d: Deployment; at: string; now: number; failed: boolean }) {
  const word = wordOf(d)
  if (word.busy) {
    return (
      <span className="text-warning">
        {word.label} · {stopwatch(now - runningSince(d))}
      </span>
    )
  }
  const live = d.status === 'active'
  const says = live || (!failed && ['cancelled', 'skipped'].includes(d.status)) || wasStopped(d)
  return (
    <time dateTime={d.createdAt} title={absoluteTime(d.createdAt)}>
      {says && <span className={cn(live && 'text-fg')}>{word.label} · </span>}
      {at}
    </time>
  )
}

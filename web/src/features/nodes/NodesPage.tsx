import { Plus } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { NotYours } from '@/components/NotYours'
import { Page } from '@/components/Page'
import { ActionRow, Dot, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import { useFresh } from '@/lib/motion'
import { useIsAdmin } from '@/lib/queries'
import type { ClusterNode } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { AddServerDialog } from './AddServerDialog'
import { Meter } from './Meter'
import { inOrder, inTone, MEASURES, share, standing, toneOf, troubles, usage, type Told } from './node'
import { lastCount, useAddServer, useServers, useTold } from './servers'
import { ServerView } from './ServerView'

/** Servers (experience.md, "Servers"): with one, that server; with more, a row each, trouble first. */
export function NodesPage() {
  const servers = useServers()
  const failure = useFailure({ data: servers.list, error: servers.error })
  const isAdmin = useIsAdmin()
  const adding = useAddServer()
  const told = useTold()
  if (!isAdmin) return <NotYours who="administrators" />
  if (failure) return <PageError className="h-full" error={failure} onRetry={() => void servers.refetch()} />
  const list = servers.list
  if (!list || !told.ready) return <ListShape />
  return (
    <>
      {list.length === 1 ? (
        <ServerView key={list[0].id} node={list[0]} servers={list} told={told} onAdd={adding.add} />
      ) : (
        <Page>
          <h1 className="sr-only">Servers</h1>
          {list.length === 0 ? (
            <EmptyState
              title="No servers yet"
              description="Your projects run on them."
              action={
                <Button variant="primary" size="lg" onClick={adding.add}>
                  Add Server
                </Button>
              }
            />
          ) : (
            <Fleet list={list} told={told} onAdd={adding.add} />
          )}
        </Page>
      )}
      <AddServerDialog open={adding.open} onOpenChange={adding.onOpenChange} />
    </>
  )
}

/** What the last visit saw, on its way: one server's page, or as many rows. */
function ListShape() {
  const count = lastCount()
  if (count === 1) return <ServerShape />
  return (
    <Page>
      <div className="pane divide-y divide-border animate-appear" role="status" aria-label="Loading">
        <div className="h-9" />
        {Array.from({ length: Math.min(count, 12) }, (_, i) => (
          <div key={i}>
            <div className="flex h-[52px] items-center gap-4 px-5">
              <Skeleton className="size-2 rounded-full" />
              <Skeleton className="h-3 w-24" />
            </div>
          </div>
        ))}
      </div>
    </Page>
  )
}

/** A server on its way: its name, its meters, what runs on it. */
export function ServerShape() {
  return (
    <Page>
      <div className="flex flex-col gap-10 animate-appear" role="status" aria-label="Loading">
        <Skeleton className="h-9 w-52" />
        <div className="pane h-[109px]" />
        <SkeletonRows rows={5} mark className="mt-[42px]" />
      </div>
    </Page>
  )
}

function Fleet({ list, told, onAdd }: { list: ClusterNode[]; told: Told; onAdd: () => void }) {
  const [fresh, markFresh] = useFresh()
  const phone = useMediaQuery(PHONE)
  // A server that joins while the list is open marks its place.
  const waiting = useRef(new Set<string>())
  useEffect(() => {
    for (const n of list) {
      if (n.status === 'pending') waiting.current.add(n.id)
      else if (n.online && waiting.current.delete(n.id)) markFresh(n.id)
    }
  }, [list, markFresh])
  return (
    <Group>
      {/* Over the meters, wherever the rows have them. */}
      <div aria-hidden className="flex h-9 items-center px-5 text-caption text-fg-subtle">
        <span className="w-6 shrink-0 sm:flex-1" />
        <span className={cn(columns, 'mr-7 max-sm:flex-1')}>
          {MEASURES.map((m) => (
            <span key={m.id}>{m.label}</span>
          ))}
        </span>
      </div>
      {inOrder(list, told).map((n) => (
        <ServerRow key={n.id} node={n} told={told} phone={phone} fresh={fresh === n.id} />
      ))}
      <ActionRow icon={<Plus />} onPress={onAdd}>
        Add Server
      </ActionRow>
    </Group>
  )
}

/** Where the meters have no place beside a name. */
const PHONE = '(max-width: 639px)'

const columns = 'grid grid-cols-3 gap-3.5 sm:grid-cols-[repeat(3,5rem)] sm:gap-4'

/** A name and three meters, on a phone below the name; a word only when it is not simply online. */
function ServerRow({ node: n, told, phone, fresh }: { node: ClusterNode; told: Told; phone: boolean; fresh: boolean }) {
  const now = standing(n, told)
  const figures = <Figures node={n} told={told} />
  // Work under way moves its dot; only trouble colours the words.
  const tone = !now.busy && (now.tone === 'danger' || now.tone === 'warning') ? now.tone : undefined
  return (
    <div style={{ viewTransitionName: `server-${n.id}` }} className={cn(fresh && 'animate-row-fresh')}>
      <Row
        to={{ to: '/servers/$serverId', params: { serverId: n.id } }}
        lead={<Dot tone={now.tone} label={now.word ? undefined : 'Online'} className={cn(now.busy && 'animate-pulse-dot')} />}
        title={<span className="line-clamp-2 [overflow-wrap:anywhere] whitespace-normal">{n.name}</span>}
        note={
          now.answers && phone ? (
            <>
              {now.word}
              <span className="mt-1 block">{figures}</span>
            </>
          ) : (
            now.answers && now.word
          )
        }
        tone={tone}
        value={
          !now.answers ? (
            <span className={tone && inTone[tone]}>{now.word}</span>
          ) : phone ? undefined : (
            figures
          )
        }
      />
    </div>
  )
}

function Figures({ node: n, told }: { node: ClusterNode; told: Told }) {
  const use = usage(n)
  const found = troubles(n, told)
  return (
    <span data-whole className={cn(columns, 'text-caption text-fg-muted tabular-nums')}>
      {MEASURES.map(({ id, label }) => {
        const tone = toneOf(id, found)
        return (
          <span key={id} className="flex items-center gap-2">
            <Meter value={use[id]} tone={tone} className="flex-1" />
            <span className={cn('w-9 text-right', tone && inTone[tone])}>
              <span className="sr-only">{label} </span>
              {share(use[id])}
            </span>
          </span>
        )
      })}
    </span>
  )
}

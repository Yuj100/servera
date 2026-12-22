import { useEffect, useRef } from 'react'
import { Page } from '@/components/Page'
import { Dot, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import { useFresh } from '@/lib/motion'
import { useIsAdmin } from '@/lib/queries'
import type { ClusterNode } from '@/lib/types'
import { AddServerDialog } from './AddServerDialog'
import { Meter } from './Meter'
import { HIGH, inOrder, MEASURES, share, standing, usage, type Measure, type Told } from './node'
import { lastCount, useAddServer, useServers, useTold } from './servers'
import { ServerView } from './ServerView'

/** Servers (experience.md, "Servers"): with one, that server; with more, a row each, trouble first. */
export function NodesPage() {
  const servers = useServers()
  const isAdmin = useIsAdmin()
  const adding = useAddServer()
  const told = useTold()
  if (!isAdmin) return <NotYours />
  if (servers.isPending || !told.ready) return <ListShape />
  const list = servers.list
  if (!list) return <PageError className="h-full" message={errorMessage(servers.error)} onRetry={() => void servers.refetch()} />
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

/** Servers are the installation's: its administrator's place (ADR 0042). */
export function NotYours() {
  return (
    <Page>
      <EmptyState title="Servers are for administrators" description="Ask an administrator of this Servera." />
    </Page>
  )
}

/** What the last visit saw, on its way: one server's page, or as many rows. */
function ListShape() {
  const count = lastCount()
  if (count === 1) return <ServerShape />
  return (
    <Page>
      <div className="pane mt-[42px] divide-y divide-border animate-appear" role="status" aria-label="Loading">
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
    <Group action={<Button size="sm" className="ml-auto" onClick={onAdd}>Add Server</Button>}>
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
    </Group>
  )
}

/** Where the meters have no place beside a name. */
const PHONE = '(max-width: 639px)'

const columns = 'grid grid-cols-3 gap-3.5 sm:grid-cols-[repeat(3,6.25rem)] sm:gap-6'

/** A name and three meters, on a phone below the name; a word only when it is not simply online. */
function ServerRow({ node: n, told, phone, fresh }: { node: ClusterNode; told: Told; phone: boolean; fresh: boolean }) {
  const now = standing(n, told)
  const use = usage(n)
  // Work under way moves its dot; only trouble colours the words.
  const tone = !now.busy && (now.tone === 'danger' || now.tone === 'warning') ? now.tone : undefined
  return (
    <div style={{ viewTransitionName: `server-${n.id}` }} className={cn(fresh && 'animate-row-fresh')}>
      <Row
        to={{ to: '/servers/$serverId', params: { serverId: n.id } }}
        lead={<Dot tone={now.tone} label={now.word ? undefined : 'Online'} className={cn(now.busy && 'animate-pulse-dot')} />}
        title={n.name}
        note={
          now.answers && phone ? (
            <>
              {now.word}
              {/* The place at the end of the row is empty then. */}
              <Figures use={use} className="mt-1 -mr-4" />
            </>
          ) : (
            now.answers && now.word
          )
        }
        tone={tone}
        value={
          !now.answers ? (
            <span className={tone && { danger: 'text-danger', warning: 'text-warning' }[tone]}>{now.word}</span>
          ) : phone ? undefined : (
            <Figures use={use} />
          )
        }
      />
    </div>
  )
}

function Figures({ use, className }: { use: Record<Measure, number | undefined>; className?: string }) {
  return (
    <span className={cn(columns, 'text-caption text-fg-muted tabular-nums', className)}>
      {MEASURES.map(({ id, label }) => {
        const value = use[id]
        return (
          <span key={id} className="flex items-center gap-2">
            <Meter value={value} className="flex-1" />
            <span className={cn('w-9 text-right', value != null && value > HIGH && 'text-danger')}>
              <span className="sr-only">{label} </span>
              {share(value)}
            </span>
          </span>
        )
      })}
    </span>
  )
}

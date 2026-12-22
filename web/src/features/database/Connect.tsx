import { Link } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { FactsWaiting, HIDDEN, ShowButton, Value } from '@/components/ConnectFacts'
import { Fact, Facts } from '@/components/Fact'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import { Segmented } from '@/components/ui/Tabs'
import { errorMessage } from '@/lib/api'
import { useVariables } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import { aroundPassword, isKnown, waysTo, type Way } from './connection'
import { Joints } from './Joints'

/** In a URL, where it only holds the place. */
const SHORT = '•••'

/** Everything a client asks for, ready to copy. For those who may read the database's variables. */
export function ConnectButton({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const allowed = useCanDeploy(ctx.projectId)
  const [open, setOpen] = useState(false)
  if (!allowed || !isKnown(service)) return null
  return (
    <>
      <Button onClick={() => setOpen(true)}>Connect</Button>
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent size="lg" title={`Connect to ${service.name}`}>
          <Ways ctx={ctx} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

/**
 * How a database is reached, in one line: its connection string without the password, the public one
 * where it has one. `otherwise` stands there for whoever may not read it, and for one Servera does not know.
 */
export function ConnectionString({ ctx, otherwise }: { ctx: ServiceContext; otherwise: ReactNode }) {
  const { service, state } = ctx.node
  const allowed = useCanDeploy(ctx.projectId)
  const mine = allowed && isKnown(service) && state?.is !== 'none'
  const vars = useVariables(service.id, ctx.environment.id, mine)
  const failure = useFailure(vars)
  if (!mine || failure) return otherwise
  const way = vars.data && waysTo(service, vars.data).findLast((w) => w.id !== 'pooled')
  const text = way && (way.url ?? `${way.host}:${way.port}`)
  return (
    <Group>
      <Row title={text ? <Joints text={masked(text)} at={ADDRESS} /> : <Skeleton className="h-3 w-72 max-w-full animate-appear" />} value={way?.id === 'private' ? 'Private' : undefined}>
        {text && (
          <span className="-mr-2">
            <CopyButton value={text} label="Copy Connection String" />
          </span>
        )}
      </Row>
    </Group>
  )
}

/** Where the line is too short, an address breaks before its host and its port. */
const ADDRESS = /(?<=@)|(?=:\d+(?:\/|$))/

function masked(url: string): string {
  const around = aroundPassword(url)
  return around ? `${around[0]}${SHORT}${around[1]}` : url
}

const NAMES: Record<Way['id'], string> = { private: 'Private', pooled: 'Pooled', public: 'Public' }

function Ways({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const vars = useVariables(service.id, ctx.environment.id)
  const [picked, setPicked] = useState<Way['id']>('private')
  const [shown, setShown] = useState(false)
  if (vars.isError) return <ErrorState message={errorMessage(vars.error)} onRetry={() => void vars.refetch()} />
  const ways = vars.data ? waysTo(service, vars.data) : []
  const way = ways.find((w) => w.id === picked) ?? ways[0]
  if (!way) return <FactsWaiting widths={['w-72', 'w-44', 'w-52', 'w-10', 'w-16', 'w-20', 'w-12']} />
  return (
    <div className="flex flex-col gap-3">
      {ways.length > 1 && <Segmented label="From" className="self-start" value={way.id} onChange={setPicked} options={ways.map((w) => ({ value: w.id, label: NAMES[w.id] }))} />}
      <Facts>
        {way.url && <Value short name="URL" text={way.url} shown={<Joints text={shown ? way.url : masked(way.url)} at={ADDRESS} />} />}
        {/* Where the line is too short, a reference breaks before its name. */}
        {way.reference && <Value short name="Reference" text={way.reference} shown={<Joints text={way.reference} at={/(?=\.[^.]*$)/} />} />}
        <Value short name="Host" text={way.host} />
        <Value short name="Port" text={way.port} />
        <Value short name="User" text={way.user} />
        {way.password ? (
          <Value short name="Password" text={way.password} shown={shown ? way.password : HIDDEN}>
            <ShowButton shown={shown} onChange={setShown} />
          </Value>
        ) : (
          <Fact name="Password" short>
            <span className="text-fg-muted">Sealed</span>
          </Fact>
        )}
        {way.database && <Value short name="Database" text={way.database} />}
        {!service.standbyOf && !ways.some((w) => w.id === 'public') && (
          <Link
            to="."
            search={(prev) => ({ ...prev, tab: 'settings', section: 'networking', target: 'public' })}
            className="block transition-colors hover:text-fg focus-visible:-outline-offset-2"
          >
            <Fact name="Public" short end={<ChevronRight className="mr-2 size-4 self-center text-fg-subtle" aria-hidden />}>
              <span className="text-fg-muted">Off</span>
            </Fact>
          </Link>
        )}
      </Facts>
    </div>
  )
}

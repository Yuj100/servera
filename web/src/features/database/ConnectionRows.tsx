import { Link } from '@tanstack/react-router'
import { ChevronRight, Eye, EyeOff, Minus, Plus } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Row } from '@/components/Pane'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Input, Switch } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { Segmented } from '@/components/ui/Tabs'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { usePutPooling, useServiceConfig, useVariables } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import { aroundPassword, isKnown, privateHost, waysTo, type Way } from './connection'

/** Where the database is reached; behind it everything a client asks for, ready to copy. */
export function ConnectionRow({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const allowed = useCanDeploy(ctx.projectId)
  const [open, setOpen] = useState(false)
  if (!isKnown(service)) return null
  return (
    <>
      <Row
        title="Connection"
        value={<span className={cn('block font-mono text-caption', allowed ? 'max-w-80 truncate max-sm:hidden' : 'max-w-52 text-right wrap-anywhere whitespace-normal sm:max-w-80')}>{privateHost(service)}</span>}
        onPress={allowed ? () => setOpen(true) : undefined}
      />
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent size="lg" title={`Connect to ${service.name}`}>
          <Ways ctx={ctx} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

const NAMES: Record<Way['id'], string> = { private: 'Private', pooled: 'Pooled', public: 'Public' }
const HIDDEN = '••••••••'
/** In a URL, where it only holds the place. */
const SHORT = '•••'

function Ways({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const vars = useVariables(service.id, ctx.environment.id)
  const [picked, setPicked] = useState<Way['id']>('private')
  const [shown, setShown] = useState(false)
  if (vars.isError) return <ErrorState message={errorMessage(vars.error)} onRetry={() => void vars.refetch()} />
  const ways = vars.data ? waysTo(service, vars.data) : []
  const way = ways.find((w) => w.id === picked) ?? ways[0]
  if (!way) return <Waiting />
  const around = way.url && aroundPassword(way.url)
  return (
    <div className="flex flex-col gap-3">
      {ways.length > 1 && <Segmented label="From" className="self-start" value={way.id} onChange={setPicked} options={ways.map((w) => ({ value: w.id, label: NAMES[w.id] }))} />}
      <dl className="divide-y divide-border">
        {way.url && <Fact name="URL" text={way.url} shown={around && !shown ? `${around[0]}${SHORT}${around[1]}` : way.url} />}
        {way.reference && <Fact name="Reference" text={way.reference} />}
        <Fact name="Host" text={way.host} />
        <Fact name="Port" text={way.port} />
        <Fact name="User" text={way.user} />
        {way.password ? (
          <Fact name="Password" text={way.password} shown={shown ? way.password : HIDDEN}>
            <IconButton size="sm" label={shown ? 'Hide' : 'Show'} aria-pressed={shown} onClick={() => setShown(!shown)}>
              {shown ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </IconButton>
          </Fact>
        ) : (
          <Line name="Password">Sealed</Line>
        )}
        {way.database && <Fact name="Database" text={way.database} />}
        {!service.standbyOf && !ways.some((w) => w.id === 'public') && (
          <Link
            to="."
            search={(prev) => ({ ...prev, tab: 'settings', section: 'networking', target: 'public' })}
            className="block transition-colors hover:text-fg focus-visible:-outline-offset-2 [&_dd]:text-inherit"
          >
            <Line name="Public" end={<ChevronRight className="mr-2 size-4 self-center text-fg-subtle" aria-hidden />}>
              Off
            </Line>
          </Link>
        )}
      </dl>
    </div>
  )
}

/** One thing a client asks for, and its copy. */
function Fact({ name, text, shown = text, children }: { name: string; text: string; shown?: string; children?: ReactNode }) {
  // Where a line is too short, an address breaks before its host, a reference before its name.
  const before = shown.slice(0, shown.startsWith('${') ? shown.lastIndexOf('.') : shown.lastIndexOf('@') + 1)
  return (
    <Line
      name={name}
      end={
        <>
          {children}
          <CopyButton value={text} label={`Copy ${name}`} />
        </>
      }
    >
      <span className="font-mono text-caption wrap-anywhere text-fg">
        {before && (
          <>
            {before}
            <wbr />
          </>
        )}
        {shown.slice(before.length)}
      </span>
    </Line>
  )
}

function Line({ name, end, children }: { name: string; end?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-11 items-center gap-3 py-1 max-sm:gap-2">
      <dt className="w-20 shrink-0 text-body text-fg-muted max-sm:w-18">{name}</dt>
      <dd className="min-w-0 flex-1 text-body text-fg-muted">{children}</dd>
      {end && <span className="-mr-1 flex shrink-0">{end}</span>}
    </div>
  )
}

function Waiting() {
  return (
    <div role="status" aria-label="Loading" className="divide-y divide-border animate-appear">
      {['w-72', 'w-44', 'w-52', 'w-10', 'w-16', 'w-20', 'w-12'].map((w, i) => (
        <div key={i} className="flex h-11 items-center gap-3">
          <span className="w-20 shrink-0">
            <Skeleton className="h-3 w-12" />
          </span>
          <Skeleton className={`h-3 max-w-full ${w}`} />
        </div>
      ))}
    </div>
  )
}

const SMALLEST = 1
const LARGEST = 1000
const USUAL = 20

/**
 * PgBouncer beside a Postgres (ADR 0062). It takes effect as it is switched, without a deploy; apps go
 * through it once they use its reference, which stands under the switch while it is on.
 */
export function PoolingRows({ ctx }: { ctx: ServiceContext }) {
  const { service, config } = ctx.node
  const canEdit = useCanDeploy(ctx.projectId)
  const saved = useServiceConfig(service.id, ctx.environment.id)
  const put = usePutPooling(service.id, ctx.environment.id)
  const pooling = put.isPending ? put.variables : (saved.data ?? config).database?.pooling
  const on = pooling?.enabled ?? false
  const reference = `\${{${service.name}.DATABASE_POOL_URL}}`
  return (
    <>
      <Row title="Connection pooling" value={canEdit ? undefined : on ? 'On' : 'Off'}>
        {canEdit && <Switch label="Connection pooling" checked={on} onChange={(enabled) => !put.isPending && put.mutate({ enabled, poolSize: pooling?.poolSize })} />}
      </Row>
      {on && (
        <Row title="Pooled connection" className="animate-fade-in">
          <span className="max-w-80 truncate font-mono text-caption text-fg-muted max-sm:hidden">{reference}</span>
          <CopyButton value={reference} label="Copy Reference" />
        </Row>
      )}
      {on && <PoolSize size={pooling?.poolSize || USUAL} canEdit={canEdit} onSave={(poolSize) => put.mutate({ enabled: true, poolSize })} />}
    </>
  )
}

/** How many of the database's connections it shares out. Saved once the typing or stepping stops. */
function PoolSize({ size, canEdit, onSave }: { size: number; canEdit: boolean; onSave: (size: number) => void }) {
  const [typed, setTyped] = useState<string>()
  const text = typed ?? String(size)
  const wrong = !/^\d+$/.test(text) || Number(text) < SMALLEST || Number(text) > LARGEST
  const save = useRef<() => void>(() => {})
  useEffect(() => {
    save.current = () => {
      if (typed === undefined || wrong) return
      if (Number(typed) !== size) onSave(Number(typed))
      setTyped(undefined)
    }
  })
  useEffect(() => {
    if (typed === undefined) return
    const soon = setTimeout(() => save.current(), 900)
    return () => clearTimeout(soon)
  }, [typed])
  // Leaving the page saves it too.
  useEffect(() => () => save.current(), [])
  const step = (by: number) => {
    // By fives, on fives: 20, 25, 30.
    const next = by > 0 ? Math.floor(Number(text) / 5) * 5 + 5 : Math.ceil(Number(text) / 5) * 5 - 5
    setTyped(String(Math.min(LARGEST, Math.max(SMALLEST, next || SMALLEST))))
  }
  if (!canEdit) return <Row title="Pool size" value={size} />
  return (
    <Row title={<label htmlFor="pool-size">Pool size</label>} note={wrong && typed !== '' ? `Between ${SMALLEST} and ${LARGEST}` : undefined} tone="danger" className="py-1.5! animate-fade-in">
      <span className="relative block w-32 max-sm:w-full">
        <Input
          id="pool-size"
          inputMode="numeric"
          autoComplete="off"
          value={text}
          aria-invalid={wrong || undefined}
          className="pr-20! tabular-nums"
          onChange={(e) => setTyped(e.target.value.trim())}
          onBlur={() => (typed === '' ? setTyped(undefined) : save.current())}
          onKeyDown={(e) => {
            if (e.key === 'Enter') save.current()
            if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
              e.preventDefault()
              step(e.key === 'ArrowUp' ? 1 : -1)
            }
            if (e.key === 'Escape' && typed !== undefined) {
              e.stopPropagation()
              setTyped(undefined)
            }
          }}
        />
        <span className="absolute inset-y-1 right-1 flex">
          <IconButton size="sm" tooltip={false} label="Fewer connections" disabled={Number(text) <= SMALLEST} onClick={() => step(-1)}>
            <Minus className="size-4" />
          </IconButton>
          <IconButton size="sm" tooltip={false} label="More connections" disabled={Number(text) >= LARGEST} onClick={() => step(1)}>
            <Plus className="size-4" />
          </IconButton>
        </span>
      </span>
    </Row>
  )
}

import { ChevronDown } from 'lucide-react'
import { Component, lazy, Suspense, useRef, useState, type ReactNode } from 'react'
import { Closer } from '@/components/Closer'
import { NotYours } from '@/components/NotYours'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { MenuChoice, MenuChoices, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Segmented } from '@/components/ui/Tabs'
import { cn } from '@/lib/cn'
import { useNodes } from '@/lib/queries'
import { replicasWithNodes } from '@/lib/replicas'
import { isInProgress } from '@/lib/status'
import { useCovered } from '@/lib/useCovered'
import { useCanDeploy } from '@/lib/workspace'
import { changesPill } from '../project/changesPill'
import { useServiceActions } from './serviceActions'
import type { ServiceContext } from './ServicePage'
import { endLine, type End, type TerminalMode } from './terminalProtocol'

// xterm.js is loaded only when a terminal opens, so the dashboard's first load does not grow.
const TerminalView = lazy(() => import('./TerminalView'))

/** A database's own client, by the name it is typed with. */
const CLIENTS: Record<string, string> = { postgres: 'psql', mysql: 'mysql', mariadb: 'mariadb', valkey: 'valkey-cli', redis: 'redis-cli', mongo: 'mongosh' }

/**
 * A shell in the service's running container, on the exec WebSocket `servera ssh` uses: only the terminal,
 * as large as the window. A database opens with its own client, as `servera connect` does.
 */
export function TerminalTab({ ctx, atOnce, onClose }: { ctx: ServiceContext; atOnce: boolean; onClose: () => void }) {
  const { service, state: is, deployment, replicas } = ctx.node
  const allowed = useCanDeploy(ctx.projectId)
  const client = service.kind === 'database' ? (CLIENTS[service.template] ?? 'Client') : undefined
  const running = deployment && ['online', 'down', 'unknown'].includes(is?.is) ? deployment : undefined
  // `of` is the deployment the session runs in; there is none before the first.
  const [session, setSession] = useState({ n: 0, mode: (client ? 'db' : 'shell') as TerminalMode, replica: 0, of: running?.id })
  const [state, setState] = useState<'connecting' | 'live' | 'over'>('connecting')
  // Why the last one ended: it stays while the next one is on its way.
  const [end, setEnd] = useState<{ why: End; blank: boolean } | null>(null)
  const screen = useRef<HTMLDivElement>(null)
  const covered = useCovered()
  if (running && !session.of) setSession({ ...session, of: running.id })

  const start = (to: Partial<Pick<typeof session, 'mode' | 'replica'>> = {}) => {
    const count = replicas?.length || 1
    setState('connecting')
    setSession((s) => ({ ...s, replica: s.replica < count ? s.replica : 0, ...to, n: s.n + 1 }))
  }
  /** Another client or replica: a clean screen. */
  const change = (to: Parameters<typeof start>[0]) => {
    setEnd(null)
    start(to)
  }
  // Another try would be answered the same.
  const final = end?.why.by === 'no shell' || end?.why.by === 'refused'
  const again = () => running && state === 'over' && !final && start()

  const line = end && endLine(end.why, service.name, { running: !!running, replaced: !!running && running.id !== session.of })
  const reconnect = running && !final && (
    <Button size={end?.blank ? 'md' : 'sm'} variant="primary" loading={state === 'connecting'} onClick={again}>
      Reconnect
    </Button>
  )

  return (
    <Closer
      title="Terminal"
      atOnce={atOnce}
      onClose={onClose}
      aside={
        allowed &&
        session.of && (
          <>
            {client && (
              <Segmented
                label="What to open"
                value={session.mode}
                onChange={(mode) => mode !== session.mode && change({ mode })}
                options={[
                  { value: 'db', label: client },
                  { value: 'shell', label: 'Shell' },
                ]}
              />
            )}
            {(replicas?.length ?? 0) > 1 && <Replicas ctx={ctx} value={session.replica} onChange={(replica) => change({ replica })} onClosed={() => screen.current?.querySelector('textarea')?.focus()} />}
          </>
        )
      }
    >
      {!allowed ? (
        <NotYours who="viewers" />
      ) : !session.of ? (
        <Off ctx={ctx} />
      ) : (
        <div ref={screen} className="relative h-full" data-escape={state === 'live' || undefined}>
          <div className={cn('h-full pl-5 sm:pl-15', end ? 'pb-(--foot)' : 'max-md:pb-(--foot) md:pb-3 pointer-coarse:max-md:has-[textarea:focus]:pb-[max(4px,env(safe-area-inset-bottom))]')} style={{ paddingBottom: covered || undefined }}>
            <Loaded>
              <Suspense>
                <TerminalView
                  serviceId={service.id}
                  environmentId={ctx.environment.id}
                  mode={session.mode}
                  replica={session.replica}
                  session={session.n}
                  onLive={() => {
                    setState('live')
                    setEnd(null)
                    setSession((s) => ({ ...s, of: running?.id ?? s.of }))
                  }}
                  onEnd={(why, blank) => {
                    setState('over')
                    setEnd({ why, blank })
                  }}
                  onAgain={again}
                  onLeave={onClose}
                />
              </Suspense>
            </Loaded>
          </div>
          {state === 'connecting' && !end && <p className="absolute top-0 left-4 animate-appear font-mono text-caption text-fg-muted sm:left-15">Connecting…</p>}
          <div role="status">
            {end &&
              (end.blank ? (
                <EmptyState className="absolute inset-0 bg-bg" title={line} action={reconnect} />
              ) : (
                <div className={changesPill}>
                  <span className={cn('min-w-0 truncate', reconnect ? 'pr-3' : 'py-1.5 pr-3.5')}>{line}</span>
                  {reconnect}
                </div>
              ))}
          </div>
        </div>
      )}
    </Closer>
  )
}

function Replicas({ ctx, value, onChange, onClosed }: { ctx: ServiceContext; value: number; onChange: (replica: number) => void; onClosed: () => void }) {
  const nodes = useNodes(30_000)
  const replicas = replicasWithNodes(ctx.node.deployment, ctx.node.replicas ?? [], nodes.data)
  const spread = new Set(replicas.map((r) => r.node)).size > 1
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <Button className="pr-3">
          Replica {value + 1}
          <ChevronDown className="size-3.5 text-fg-muted" aria-hidden />
        </Button>
      </MenuTrigger>
      {/* The keyboard is the terminal's, whatever was chosen. */}
      <MenuContent
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          onClosed()
        }}
      >
        <MenuChoices value={String(value)} onChange={(v) => Number(v) !== value && onChange(Number(v))}>
          {replicas.map((r) => (
            <MenuChoice key={r.name} value={String(r.index)} hint={spread ? (r.node ?? undefined) : undefined}>
              Replica {r.index + 1}
            </MenuChoice>
          ))}
        </MenuChoices>
      </MenuContent>
    </MenuRoot>
  )
}

/** Opened by a link while no container runs: why, and the way to start one. The terminal opens once it runs. */
function Off({ ctx }: { ctx: ServiceContext }) {
  const { service, state, deployment, next } = ctx.node
  const { actions } = useServiceActions(ctx.projectId, ctx.environment.id, ctx.node)
  const busy = !!next || (!!deployment && isInProgress(deployment.status))
  const start = actions.find((a) => a.id === 'wake' || a.id === 'deploy' || a.id === 'redeploy')
  if (state?.is === 'idle') return <EmptyState className="h-full" title={`${service.name} is idle`} description="A request starts it." />
  if (state?.is === 'scheduled') return <EmptyState className="h-full" title={`${service.name} runs only at its times`} />
  return (
    <EmptyState
      className="h-full"
      title={state?.is === 'asleep' ? `${service.name} is asleep` : `${service.name} is not running${busy ? ' yet' : ''}`}
      action={
        start && (
          <Button variant="primary" loading={start.pending} onClick={start.run}>
            {start.label}
          </Button>
        )
      }
    />
  )
}

/** The terminal is a file of its own; without it (offline, or Servera was upgraded since the page loaded) the page says so. */
class Loaded extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  render() {
    if (!this.state.failed) return this.props.children
    return <PageError className="h-full" title="The terminal could not load" onRetry={() => window.location.reload()} />
  }
}

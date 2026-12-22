import { useMutation, useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useEffect, useEffectEvent, useRef, useState, type FormEvent } from 'react'
import { Closer } from '@/components/Closer'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { Textarea } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { capital, latency, stopwatch } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { stripAnsi } from '@/lib/logStreams'
import { useMediaQuery } from '@/lib/mediaQuery'
import { isMac, overlayOpen } from '@/lib/platform'
import { keys } from '@/lib/queries'
import type { FunctionAnswer, LogRecord } from '@/lib/types'
import { useNow } from '@/lib/useNow'
import type { ServiceContext } from '../service/ServicePage'
import { looksJSON, placesIn, pretty, type Place } from './answer'
import type { Flight } from './flight'

const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']

/** How long to the next look at the log. A line reaches the store about half a second after it was printed, on a busy server later. */
const nextLook = (sinceAnswer: number) => (sinceAnswer < 4000 ? 400 : sinceAnswer < 20_000 ? 2000 : false)

interface Request {
  method: string
  path: string
  body: string
}

/** A request that was sent, and what came back. */
interface Sent {
  at: number
  /** The log is read from here on: the last line that was there before. */
  after?: string
  /** Where the log ended is known; otherwise nothing can be told apart, and none is shown. */
  logs: boolean
  /** There were changes in the editor that are not deployed. */
  edited: boolean
  /** Nothing of it was running, so the request starts it first. */
  idle: boolean
  answeredAt?: number
  answer?: FunctionAnswer
  error?: string
}

/**
 * Sends one request to the running function, without a domain, and shows what it answered and what it
 * printed for it (ADR 0067). It stands beside the code; where there is no room for both, over it.
 */
export function TestPanel({
  ctx,
  flight,
  edited,
  files,
  onPlace,
  onClose,
}: {
  ctx: ServiceContext
  flight: Flight
  edited: boolean
  files: string[]
  /** Leads to a line of the code. */
  onPlace: (p: Place) => void
  onClose: () => void
}) {
  const beside = useMediaQuery('(min-width: 64rem)')
  const test = useTest(ctx, flight, edited)
  const panel = useRef<HTMLElement>(null)
  useEffect(() => {
    if (!beside) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || overlayOpen()) return
      const t = e.target as HTMLElement
      // In the editor it belongs to the editor.
      if (t !== document.body && !panel.current?.contains(t)) return
      e.stopImmediatePropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [beside, onClose])

  if (!beside) {
    return (
      <Closer title="Test" onClose={onClose}>
        <div className="h-full overflow-y-auto overscroll-contain px-5 pt-1 pb-(--foot) sm:pr-8 sm:pl-15">
          <Ask test={test} />
          <Answer
            test={test}
            files={files}
            onPlace={(p) => {
              // The code lies under it.
              onClose()
              onPlace(p)
            }}
          />
        </div>
      </Closer>
    )
  }
  return (
    <aside ref={panel} aria-label="Test" className="pane mt-3 mr-4 flex max-h-[calc(100%-28px)] w-[clamp(380px,34vw,560px)] shrink-0 animate-fade-in flex-col self-start overflow-hidden">
      <header className="flex h-14 shrink-0 items-center gap-1 pr-3 pl-5">
        <h2 className="flex-1 text-body font-semibold">Test</h2>
        <IconButton label="Close" tooltip={false} onClick={onClose}>
          <X className="size-[18px]" />
        </IconButton>
      </header>
      <div className="shrink-0 px-5">
        <Ask test={test} />
      </div>
      <div className="min-h-0 overflow-y-auto overscroll-contain px-5 pb-5 [mask-image:linear-gradient(to_bottom,transparent_4px,#000_20px)]">
        <Answer test={test} files={files} onPlace={onPlace} />
      </div>
    </aside>
  )
}

type Test = ReturnType<typeof useTest>

function useTest(ctx: ServiceContext, flight: Flight, edited: boolean) {
  const { service, deployment } = ctx.node
  const envId = ctx.environment.id
  const [request, setRequest] = useKept<Request>(`code.request:${service.id}:${envId}`, { method: 'GET', path: '/', body: '' })
  const [sent, setSent] = useState<Sent>()
  // The answer before stays in its place until the next one is there.
  const [last, setLast] = useState<Sent>()
  // It was asked for while a deployment was on its way: the answer is to be the new code's.
  const [waits, setWaits] = useState(false)
  const running = deployment?.status === 'active'

  const send = useMutation({
    onMutate: () => setWaits(false),
    mutationFn: async ({ method, path, body }: Request) => {
      let now: Sent = { at: Date.now(), logs: false, edited, idle: ctx.node.state?.is === 'idle' }
      setSent(now)
      const before = await api.logs(ctx.projectId, envId, { from: '15m', services: [service.id], limit: 1 }).catch(() => null)
      if (before) setSent((now = { ...now, after: before.newest, logs: true }))
      const done = await api
        .invokeFunction(service.id, envId, {
          method,
          path: path.startsWith('/') ? path : `/${path}`,
          body: method === 'GET' ? undefined : body,
          headers: method !== 'GET' && looksJSON(body) ? { 'content-type': 'application/json' } : undefined,
        })
        .then(
          (answer) => ({ answer }),
          (e: unknown) => ({ error: errorMessage(e) }),
        )
      const answered = { ...now, ...done, answeredAt: Date.now() }
      setSent(answered)
      setLast(answered)
    },
  })

  const go = () => {
    if (send.isPending || waits) return
    if (flight.up) setWaits(true)
    else if (running) send.mutate(request)
  }
  const live = flight.d?.status === 'active'
  if (waits && !flight.up && !live) setWaits(false)
  const landed = useEffectEvent(() => send.mutate(request))
  useEffect(() => {
    if (waits && live) landed()
  }, [waits, live])

  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== 'Enter' || !(isMac ? e.metaKey : e.ctrlKey) || e.altKey || e.shiftKey || overlayOpen()) return
    e.preventDefault()
    e.stopPropagation()
    go()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [])

  return { ctx, request, setRequest, go, ready: running || flight.up, waits, busy: send.isPending, sent, last }
}

/** The request, in one field as an address is. */
function Ask({ test: { request, setRequest, go, ready, waits, busy } }: { test: Test }) {
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    go()
  }
  return (
    <form onSubmit={onSubmit} className="flex flex-col gap-2">
      {/* The button is a step off the field, whatever the field stands on. */}
      <div className="flex h-10 items-center rounded-control bg-[var(--field)] pr-1 [--surface-2:color-mix(in_srgb,var(--fg)_10%,transparent)] [--surface-3:color-mix(in_srgb,var(--fg)_16%,transparent)] transition-[box-shadow,background-color] focus-within:bg-bg focus-within:shadow-[inset_0_0_0_1.5px_var(--fg)]">
        <select
          aria-label="Method"
          value={request.method}
          onChange={(e) => setRequest({ ...request, method: e.target.value })}
          className="select-chevron h-full shrink-0 cursor-pointer appearance-none bg-transparent bg-no-repeat pr-7 pl-3.5 [field-sizing:content] text-caption font-medium focus:outline-none focus-visible:outline-none"
        >
          {METHODS.map((m) => (
            <option key={m}>{m}</option>
          ))}
        </select>
        <input
          autoFocus
          aria-label="Path"
          value={request.path}
          onChange={(e) => setRequest({ ...request, path: e.target.value })}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          placeholder="/"
          className="h-full min-w-0 flex-1 bg-transparent pr-2 pl-1 font-mono text-caption placeholder:text-fg-subtle focus:outline-none focus-visible:outline-none"
        />
        <Button type="submit" size="sm" loading={busy || waits} disabled={!ready}>
          Send
        </Button>
      </div>
      {request.method !== 'GET' && (
        <Textarea
          aria-label="Body"
          rows={4}
          value={request.body}
          onChange={(e) => setRequest({ ...request, body: e.target.value })}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          placeholder='{"hello": "world"}'
          className="max-h-72 min-h-[72px] font-mono [field-sizing:content]"
        />
      )}
    </form>
  )
}

function Answer({ test: { ctx, ready, waits, sent, last }, files, onPlace }: { test: Test; files: string[]; onPlace: (p: Place) => void }) {
  const [headers, setHeaders] = useState(false)
  const pending = !!sent && !sent.answeredAt
  const now = useNow(pending ? 1000 : null)
  const late = pending && now - sent.at >= 1000
  const shown = pending && !late ? last : sent
  const quiet = waits ? 'Waiting for the deployment' : !ready && !sent ? `${ctx.node.service.name} is not running` : ''
  return (
    <div role="status" className={cn('transition-opacity', pending && !late && 'opacity-50 delay-150')}>
      {quiet ? (
        <p className="mt-5 text-body text-fg-muted">{quiet}</p>
      ) : (
        shown && (
          <Result
            key={shown.at}
            ctx={ctx}
            sent={shown}
            clock={late ? stopwatch(now - sent.at) : undefined}
            headers={headers}
            onHeaders={() => setHeaders((h) => !h)}
            files={files}
            onPlace={onPlace}
          />
        )
      )}
    </div>
  )
}

function Result({
  ctx,
  sent,
  clock,
  headers,
  onHeaders,
  files,
  onPlace,
}: {
  ctx: ServiceContext
  sent: Sent
  /** How long it has been on its way. */
  clock?: string
  headers: boolean
  onHeaders: () => void
  files: string[]
  onPlace: (p: Place) => void
}) {
  const { answer: a, error, answeredAt } = sent
  const service = ctx.node.service.id
  const envId = ctx.environment.id
  const log = useQuery({
    queryKey: keys.functionTest(service, envId, sent.at),
    queryFn: () => api.logs(ctx.projectId, envId, { from: '15m', after: sent.after, services: [service], limit: 200 }),
    enabled: sent.logs,
    refetchInterval: () => nextLook(answeredAt ? Date.now() - answeredAt : 0),
    meta: { silent: true },
  })
  const lines = log.data?.entries ?? []
  const body = a && pretty(a.body)
  return (
    <div className="mt-5 animate-fade-in">
      {clock && (
        <p className="flex h-7 items-center text-body text-fg-muted tabular-nums">
          {sent.idle ? 'Starting' : 'Waiting'} {clock}
        </p>
      )}
      {error && <p className="text-body break-words text-danger">{capital(error)}</p>}
      {a && (
        <>
          <p className="flex h-7 items-center gap-2.5 text-body tabular-nums">
            <span className={cn('font-semibold', a.status >= 500 && 'text-danger')}>{a.status}</span>
            <span className="text-fg-muted">{latency(a.durationMs)}</span>
            {sent.edited && <span className="truncate text-fg-muted">before your changes</span>}
            <Button variant="ghost" size="xs" aria-expanded={headers} onClick={onHeaders} className="-mr-2.5 ml-auto">
              Headers
            </Button>
          </p>
          {headers && (
            <dl className="mt-1.5 grid animate-fade-in grid-cols-[minmax(96px,auto)_minmax(0,1fr)] gap-x-4 font-mono text-caption leading-5">
              {Object.entries(a.headers).map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-fg-muted">{k}</dt>
                  <dd className="break-words">{v}</dd>
                </div>
              ))}
            </dl>
          )}
          {body && <pre className="mt-3 font-mono text-caption leading-5 break-words whitespace-pre-wrap [tab-size:2]">{body}</pre>}
          {a.truncated && <p className="mt-2 text-caption text-fg-muted">Cut at 256 KB.</p>}
        </>
      )}
      {lines.length > 0 && (
        <section className="mt-7 animate-fade-in">
          <h3 className="mb-1.5 text-body font-semibold">Log</h3>
          {lines.map((l) => (
            <LogLine key={l.id} line={l} files={files} onPlace={onPlace} />
          ))}
          {log.data?.hasMore && <p className="mt-2 text-caption text-fg-muted">The rest is in Logs.</p>}
        </section>
      )}
    </div>
  )
}

function LogLine({ line, files, onPlace }: { line: LogRecord; files: string[]; onPlace: (p: Place) => void }) {
  return (
    <p className="relative font-mono text-caption leading-5 break-words whitespace-pre-wrap [tab-size:4]">
      {line.level === 'error' && <span aria-hidden className="absolute inset-y-0 -left-3 w-[3px] bg-danger" />}
      {placesIn(stripAnsi(line.message), files).map((p, i) =>
        typeof p === 'string' ? (
          p
        ) : (
          <button key={i} type="button" onClick={() => onPlace(p)} className="font-medium underline decoration-border-strong underline-offset-2 transition-colors hover:decoration-fg">
            {p.text}
          </button>
        ),
      )}
    </p>
  )
}

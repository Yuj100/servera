import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { Switch } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { keyNote, SOURCES } from '@/features/railway/sources'
import { TokenField } from '@/features/railway/TokenField'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { cloudflareQuery, keys } from '@/lib/queries'
import type { CloudflareRecord, CutoverPlan, Environment, MigrationEnv, UUID } from '@/lib/types'
import { lastCopyTook, pausesAtFirst, reviewed, switchSteps, type SwitchStep } from './migration'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: UUID
  environment: Environment
  env: MigrationEnv
  /** The move has other environments, each with a switch of its own. */
  several: boolean
  /** It leads visitors here. Without a domain there are none, and it brings the data once more. */
  leads: boolean
  /** It runs from now on. */
  onDone: () => void
  /** It runs, and waits for the command of the copy. */
  onCommand: () => void
}

/**
 * The switch of one environment before it happens (ADR 0025): what will be done, in order, with every
 * record it changes. It runs on the server; the panel follows it.
 */
export function SwitchDialog({ open, onOpenChange, several, ...rest }: Props) {
  const where = several ? ` ${rest.environment.name}` : ''
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={rest.leads ? `Switch${where} to Servera` : `Copy${where ? `${where}’s` : ' the'} Data a Last Time`}>
        <Plan {...rest} onCancel={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

/** Mounted with each opening, so what was typed and chosen starts afresh. */
function Plan({ projectId, environment, env, leads, onDone, onCommand, onCancel }: Omit<Props, 'open' | 'onOpenChange' | 'several'> & { onCancel: () => void }) {
  const qc = useQueryClient()
  const plan = useQuery({
    queryKey: keys.cutoverPlan(projectId, environment.id),
    queryFn: () => api.cutoverPlan(projectId, environment.id),
    staleTime: 0,
    gcTime: 0,
    // What stands in the way ends by itself.
    refetchInterval: (q) => (q.state.data?.blocker ? 3000 : false),
  })
  const p = plan.data
  const [chosen, setChosen] = useState<boolean>()
  const [token, setToken] = useState('')
  const [copy, setCopy] = useState(true)
  const dokploy = p?.source === 'dokploy'
  const pause = !!p && p.apps.length > 0 && (chosen ?? pausesAtFirst(p, copy))
  const steps = p ? switchSteps(p, pause, lastCopyTook(env, p.source), copy) : []
  // What an earlier try could not start again needs the key too.
  const needsToken = !!p && !p.hasToken && (pause || (dokploy ? !!env.cutover?.stopped.length : p.databases.length > 0))
  const chooseCopy = (on: boolean) => {
    setCopy(on)
    // Without a copy a pause saves nothing, so it goes off too; it can still be turned on.
    if (chosen) setChosen(undefined)
  }
  const toggles = { pause: setChosen, ...(dokploy && p.copied && { copy: chooseCopy }) } as Partial<Record<SwitchStep['id'], (on: boolean) => void>>

  const start = useMutation({
    mutationFn: () => api.startCutover(projectId, environment.id, { pause, skipCopy: !copy || undefined, hashes: reviewed(p!), token: token.trim() || undefined }),
    // The dialog says a failure itself.
    meta: { silent: true },
    onSuccess: (m) => {
      qc.setQueryData(keys.migration(projectId), m)
      if (steps.some((s) => s.id === 'command')) onCommand()
      else onDone()
    },
    onError: (e) => {
      if (isApiError(e) && e.status === 409) void plan.refetch()
    },
  })

  return (
    <Form onSend={() => start.mutate()}>
      {plan.isPending ? (
        <SkeletonRows rows={4} />
      ) : plan.isError ? (
        <ErrorState message={errorMessage(plan.error)} onRetry={() => void plan.refetch()} />
      ) : p?.blocker ? (
        <p role="status" className="text-body text-fg-muted">
          {p.blocker}
        </p>
      ) : (
        <>
          {needsToken && (
            <div className="mb-6">
              <TokenField {...SOURCES[p.source].field} value={token} onChange={setToken} note={keyNote(p.source)} />
            </div>
          )}
          <ol className="pane divide-y divide-border overflow-hidden">
            {steps.map((s, i) => (
              <StepRow key={s.id} n={i + 1} step={s} skipped={(s.id === 'pause' && !pause) || (s.id === 'copy' && !copy)} onToggle={toggles[s.id]} />
            ))}
          </ol>
        </>
      )}
      {start.error && (
        <p role="alert" className="mt-4 text-body text-danger">
          {errorMessage(start.error)}
        </p>
      )}
      <DialogFooter aside={steps.length > 0 && !p?.blocker && <p className="text-caption text-fg-muted">If it fails, {SOURCES[p!.source].name} goes on as before</p>}>
        <DialogCancel onClick={onCancel} />
        <Button type="submit" variant="primary" loading={start.isPending} disabled={!p || !!p.blocker}>
          {leads ? 'Switch' : pause ? 'Pause and Copy' : 'Copy'}
        </Button>
      </DialogFooter>
    </Form>
  )
}

function StepRow({ n, step, skipped, onToggle }: { n: number; step: SwitchStep; skipped: boolean; onToggle?: (on: boolean) => void }) {
  return (
    <li className="px-5 py-3.5">
      <div className="flex min-h-6 items-center gap-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-4">
          <span className={cn('w-2.5 shrink-0 text-body text-fg-subtle tabular-nums transition-opacity duration-surface', skipped && 'opacity-50')}>{n}</span>
          <div className="min-w-0">
            <p className={cn('text-body font-medium transition-opacity duration-surface', skipped && 'opacity-50')}>{step.title}</p>
            {step.note && <p className="mt-0.5 text-caption text-pretty text-fg-muted">{step.note}</p>}
          </div>
        </div>
        {onToggle && <Switch checked={!skipped} onChange={onToggle} label={step.title} />}
      </div>
      {step.domains && (
        <ul className="mt-2.5 flex flex-col gap-3 pl-[26px]">
          {step.domains.map((d) => (
            <li key={d.domainId} className="text-caption">
              <p className="text-body break-words">{d.hostname}</p>
              {d.mode === 'cloudflare' ? <Changes d={d} /> : <Records d={d} />}
            </li>
          ))}
        </ul>
      )}
      {step.id === 'hand' && <CouldBeOurs domains={step.domains ?? []} />}
    </li>
  )
}

type PlannedDomain = CutoverPlan['domains'][number]

/** What changes in Cloudflare: the record there now, and the one that takes its place. */
function Changes({ d }: { d: PlannedDomain }) {
  const changes = d.plan?.changes?.filter((c) => c.action !== 'keep') ?? []
  return changes.map((c, i) => (
    <p key={i} className="mt-0.5 flex flex-wrap items-center gap-x-2 text-fg-muted">
      {c.before && <RecordOf r={c.before} />}
      {c.before && c.after && <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-label="becomes" />}
      {c.after && <RecordOf r={c.after} />}
      {!c.after ? 'removed' : !c.before && 'added'}
    </p>
  ))
}

const RecordOf = ({ r }: { r: CloudflareRecord }) => (
  <span className="min-w-0 break-all">
    {r.type} {r.content}
  </span>
)

/** What to enter where the domain's DNS is. */
function Records({ d }: { d: PlannedDomain }) {
  return (d.records ?? []).map((r) => (
    <p key={r.type + r.value} className="flex min-h-8 flex-wrap items-center gap-x-2 text-fg-muted">
      <span>{r.type}</span>
      <span className="break-all">{r.name}</span>
      <ArrowRight className="size-3 shrink-0 text-fg-subtle" aria-label="to" />
      <span className="flex min-w-0 items-center gap-1">
        <span className="min-w-0 break-all text-fg">{r.value}</span>
        {!r.value.includes(' ') && <CopyButton value={r.value} label={`Copy ${r.value}`} />}
      </span>
    </p>
  ))
}

/** Domains whose DNS is on Cloudflare could be changed by Servera, if it were connected. */
function CouldBeOurs({ domains }: { domains: PlannedDomain[] }) {
  const notes = [...new Set(domains.flatMap((d) => (d.note ? [d.note] : [])))]
  const cloudflare = useQuery({ ...cloudflareQuery, enabled: notes.length > 0, staleTime: 60_000 })
  if (notes.length === 0) return null
  if (cloudflare.data?.connected === false) {
    return (
      <p className="mt-2.5 pl-[26px] text-caption text-fg-muted">
        <Link to="/settings/$pane" params={{ pane: 'domains' }} className="font-medium text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg">
          Connect Cloudflare
        </Link>{' '}
        and Servera changes the records that are there
      </p>
    )
  }
  return notes.map((n) => (
    <p key={n} className="mt-2.5 pl-[26px] text-caption text-pretty text-warning">
      {n}
    </p>
  ))
}

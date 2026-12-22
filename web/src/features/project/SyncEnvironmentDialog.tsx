import { useNavigate, useRouterState } from '@tanstack/react-router'
import { ChevronDown } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { MenuChoice, MenuChoices, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { useEnvironmentComparison, useSyncEnvironments } from '@/lib/queries'
import type { Environment } from '@/lib/types'
import { useCanDeploy } from '@/lib/workspace'
import { partsOf, requestOf, shortName, sourcesFor, suggestedOf, takenOf, toggleOne, togglePart, type Difference, type Part } from './sync'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: string
  environments: Environment[]
  target: Environment
}

/**
 * Sync (ADR 0057): what differs between another environment and this one, and copying what is chosen
 * into this one. Nothing is deployed: the copies wait here for review and deploy, like any edit.
 */
export function SyncEnvironmentDialog({ open, onOpenChange, projectId, environments, target }: Props) {
  const sources = sourcesFor(environments, target)
  // Kept for the next time: one mostly brings things from the same place.
  const [picked, setPicked] = useState<string>()
  const source = sources.find((e) => e.id === picked) ?? sources[0]
  // It opens with its list, so nothing grows; only a slow answer is waited for in the open.
  const first = useEnvironmentComparison(projectId, open ? source?.id : undefined, target.id)
  const late = useLate(open)
  return (
    <DialogRoot open={open && (late || !source || !first.isPending)} onOpenChange={onOpenChange}>
      <DialogContent
        size="lg"
        title={
          <>
            Sync {shortName(target)}
            {source && (
              <>
                {' '}
                from <Source sources={sources} source={source} onChange={setPicked} />
              </>
            )}
          </>
        }
      >
        {source ? (
          <Differences projectId={projectId} source={source} target={target} onClose={() => onOpenChange(false)} />
        ) : (
          <p className="text-body text-fg-muted">There is no other environment to copy from.</p>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** Where it is copied from, said in the title. With more than one to choose from, pressing it shows them. */
function Source({ sources, source, onChange }: { sources: Environment[]; source: Environment; onChange: (id: string) => void }) {
  if (sources.length === 1) return shortName(source)
  return (
    <MenuRoot>
      <MenuTrigger className="group inline-flex max-w-full items-center gap-1 rounded-xs">
        <span className="min-w-0 truncate">{shortName(source)}</span>
        <ChevronDown className="size-4 shrink-0 text-fg-subtle transition-colors group-hover:text-fg group-data-[state=open]:text-fg" aria-hidden />
      </MenuTrigger>
      <MenuContent align="start" className="max-h-(--radix-dropdown-menu-content-available-height) max-w-80 overflow-y-auto">
        <MenuChoices value={source.id} onChange={onChange}>
          {sources.map((e) => (
            <MenuChoice key={e.id} value={e.id}>
              {e.preview ? `#${e.preview.number} ${e.preview.title}` : e.name}
            </MenuChoice>
          ))}
        </MenuChoices>
      </MenuContent>
    </MenuRoot>
  )
}

/** Mounted with each opening, so what was chosen starts afresh. */
function Differences({ projectId, source, target, onClose }: { projectId: string; source: Environment; target: Environment; onClose: () => void }) {
  const may = useCanDeploy(projectId)
  const cmp = useEnvironmentComparison(projectId, source.id, target.id)
  const latest = useMemo(() => cmp.data && partsOf(cmp.data), [cmp.data])
  // The list stays, dimmed, while the one of another environment is read.
  const [parts, setParts] = useState(latest)
  if (latest && latest !== parts) setParts(latest)
  const reading = !latest

  // The choice starts from the suggestion, and is kept for each environment copied from.
  const [chosenBy, setChosenBy] = useState<Record<string, ReadonlySet<string>>>({})
  const suggested = useMemo(() => suggestedOf(parts ?? []), [parts])
  const chosen = chosenBy[source.id] ?? suggested
  const choose = (next: ReadonlySet<string>) => setChosenBy((was) => ({ ...was, [source.id]: next }))
  const { count, body } = requestOf(parts ?? [], chosen)

  const sync = useSyncEnvironments(projectId, target.id, { silent: true })
  const said = useSaid(projectId, target)
  const submit = () => {
    if (count === 0 || reading || sync.isPending) return
    sync.mutate(
      { from: source.id, ...body },
      {
        onSuccess: ({ copied }) => {
          said(copied)
          onClose()
        },
        // Something no longer differs: the list is read again.
        onError: () => void cmp.refetch(),
      },
    )
  }

  if (cmp.isError) return <ErrorState message={errorMessage(cmp.error)} onRetry={() => void cmp.refetch()} />
  if (!parts) return <Waiting />
  if (parts.length === 0) return <p className={cn('text-body text-fg-muted transition-opacity', reading && 'opacity-40')}>There is nothing to copy.</p>
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <div className={cn('flex flex-col gap-7 transition-opacity', reading && 'opacity-40')} inert={reading}>
        {parts.map((p) => (
          <PartOf key={p.id} part={p} chosen={chosen} choose={may ? choose : undefined} />
        ))}
      </div>
      {may && (
        <DialogFooter>
          {sync.error && (
            <p role="alert" className="mb-1 basis-full text-body text-danger">
              {isApiError(sync.error) && sync.error.status === 409 ? 'Something changed meanwhile. Look at the list again.' : errorMessage(sync.error)}
            </p>
          )}
          <p className="mr-auto text-caption text-fg-muted max-sm:w-full">Nothing is deployed yet</p>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={count === 0} loading={sync.isPending}>
            Copy {count === 0 ? 'Changes' : pluralize(count, 'Change')}
          </Button>
        </DialogFooter>
      )}
    </form>
  )
}

/** A service and what differs in it. Without `choose` it can only be read. */
function PartOf({ part, chosen, choose }: { part: Part; chosen: ReadonlySet<string>; choose?: (next: ReadonlySet<string>) => void }) {
  const taken = takenOf(part, chosen)
  const name = <h3 className="min-w-0 flex-1 truncate text-lead font-semibold">{part.name}</h3>
  const all = choose && part.rows.some((r) => !r.sealed)
  return (
    <section aria-label={part.name}>
      {all ? (
        <button
          type="button"
          role="checkbox"
          aria-checked={taken === 'some' ? 'mixed' : taken === 'all'}
          aria-label={part.name}
          onClick={() => choose(togglePart(part, chosen))}
          className="flex min-h-9 w-full items-center gap-3 rounded-xs text-left"
        >
          <CheckboxMark checked={taken === 'all'} mixed={taken === 'some'} />
          {name}
        </button>
      ) : (
        <div className={cn('flex min-h-9 items-center', choose && 'pl-[30px]')}>{name}</div>
      )}
      <ul className={cn('divide-y divide-border', choose && 'pl-[30px]')}>
        {part.rows.map((r) => (
          <li key={r.id}>
            <DifferenceRow row={r} on={chosen.has(r.id)} toggle={choose && !r.sealed ? () => choose(toggleOne(r.id, chosen)) : undefined} chooses={!!choose} />
          </li>
        ))}
      </ul>
    </section>
  )
}

function DifferenceRow({ row, on, toggle, chooses }: { row: Difference; on: boolean; toggle?: () => void; chooses: boolean }) {
  const says = (
    <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-6 gap-y-0.5 py-[11px]">
      <span className={cn('max-w-full grow wrap-anywhere', row.key && 'font-mono text-caption')}>{row.name}</span>
      {row.values ? <Values {...row.values} taken={on || !chooses} /> : <span className="shrink-0 text-fg-muted">{row.sealed ? 'Sealed, add it by hand' : row.word}</span>}
    </span>
  )
  const className = 'flex min-h-11 w-full items-start gap-3 text-left text-body'
  if (!toggle) {
    return (
      <div className={className}>
        {chooses && <span aria-hidden className="w-[18px] shrink-0" />}
        {says}
      </div>
    )
  }
  return (
    <button type="button" role="checkbox" aria-checked={on} onClick={toggle} className={cn(className, 'rounded-xs')}>
      <span className="mt-[13px]">
        <CheckboxMark checked={on} />
      </span>
      {says}
    </button>
  )
}

/** "1 → 3": what this environment has, then what it gets, each on a line of its own where they are long. */
function Values({ now, next, code, taken }: NonNullable<Difference['values']> & { taken: boolean }) {
  const say = (value: string | null, className?: string) => (value === null ? 'Not set' : <span className={cn(code && 'font-mono text-caption', className)}>{value}</span>)
  return (
    <span className="max-w-full text-fg-muted wrap-anywhere">
      <span className="inline-block max-w-full">
        {say(now)}
        <span aria-label="to" className="text-fg-subtle">
          {' → '}
        </span>
      </span>
      <span className="inline-block max-w-full">{say(next, cn('transition-colors', taken && 'text-fg'))}</span>
    </span>
  )
}

/** The shape of what comes, once it takes long enough to be noticed. */
function Waiting() {
  return (
    <div className="flex animate-appear flex-col gap-3" role="status" aria-label="Loading">
      <Skeleton className="h-5 w-32" />
      <Skeleton className="h-9" />
      <Skeleton className="h-9" />
      <Skeleton className="h-9" />
    </div>
  )
}

/** On the map the copies show by themselves, as what waits for a deploy; anywhere else it is said. */
function useSaid(projectId: string, target: Environment) {
  const navigate = useNavigate()
  const onMap = useRouterState({ select: (s) => s.location.pathname.replace(/\/$/, '') === `/projects/${projectId}` })
  return (copied: number) => {
    if (onMap) return
    toast.success(`${pluralize(copied, 'change')} copied to ${shortName(target)}`, {
      action: { label: 'Show', onClick: () => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: target.id } }) },
    })
  }
}

/** True once something has been awaited for longer than goes unnoticed. */
function useLate(waiting: boolean) {
  const [late, setLate] = useState(false)
  useEffect(() => {
    if (!waiting) return
    const t = setTimeout(() => setLate(true), 200)
    return () => {
      clearTimeout(t)
      setLate(false)
    }
  }, [waiting])
  return late
}

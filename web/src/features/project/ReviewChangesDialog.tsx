import { Link } from '@tanstack/react-router'
import { ChevronRight, Undo2 } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from 'react'
import { Code } from '@/components/code/Code'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form, Wanted } from '@/components/ui/Form'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, pluralize, relativeTime } from '@/lib/format'
import { DOUBLE_CLICK } from '@/lib/motion'
import { useCanvas, useDiscardSome, useEnvironmentChanges } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import { useDeployWaiting } from './deployWaiting'
import { Problems } from './Problems'
import { authorOf, discardAll, reviewOf, type Review, type ReviewRow } from './review'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: string
  environmentId: string
  /** Only this service's changes. */
  serviceId?: string
  onDeployed?: () => void
}

/**
 * What waits for a deploy, change by change (ADR 0056): what runs now and what will, who made it and
 * when. One can be put back, a service left out, and the deploy given a note the history keeps.
 */
export function ReviewChangesDialog({ open, onOpenChange, projectId, environmentId, serviceId, onDeployed }: Props) {
  const canvas = useCanvas(projectId, environmentId)
  const changes = useEnvironmentChanges(projectId, environmentId, open)
  const services = canvas.data?.services
  const latest = useMemo(
    () =>
      changes.data &&
      reviewOf(
        changes.data.services.filter((e) => !serviceId || e.service.id === serviceId),
        services?.map((s) => s.service),
      ),
    [changes.data, services, serviceId],
  )
  // It leaves with what was on it.
  const [review, setReview] = useState(latest)
  if (open && review !== latest) setReview(latest)
  const service = serviceId && services?.find((s) => s.service.id === serviceId)?.service.name
  const author = service && review && authorOf(review.services[0]?.rows ?? [])
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={service ? `Changes to ${service}` : 'Review Changes'} description={author ? <Author {...author} /> : undefined} size="lg">
        {!review ? (
          changes.isError ? (
            <ErrorState message={errorMessage(changes.error)} onRetry={() => void changes.refetch()} />
          ) : (
            <Waiting />
          )
        ) : (
          // Mounted with each opening, so what was chosen and typed starts afresh.
          <Body
            review={review}
            current={changes.isSuccess && !changes.isFetching}
            projectId={projectId}
            environmentId={environmentId}
            alone={!!serviceId}
            onClose={() => onOpenChange(false)}
            onDeployed={onDeployed}
          />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function Body({
  review,
  current,
  projectId,
  environmentId,
  alone,
  onClose,
  onDeployed,
}: {
  review: Review
  /** False while newer changes are on their way. */
  current: boolean
  projectId: string
  environmentId: string
  /** The dialog is about one service, which its title names. */
  alone: boolean
  onClose: () => void
  onDeployed?: () => void
}) {
  const deploy = useDeployWaiting(projectId, environmentId, onDeployed)
  const mayDeploy = useCanDeploy(projectId)
  const [out, setOut] = useState<ReadonlySet<string>>(new Set())
  const [note, setNote] = useState<string>()
  const [discarding, setDiscarding] = useState(false)
  const back = usePutBack(projectId, environmentId, review)

  // Everything put back: nothing is left to review.
  const close = useEffectEvent(onClose)
  const done = back.used && current && review.count === 0
  useEffect(() => {
    if (done) close()
  }, [done])

  if (review.count === 0) return <p className="text-body text-fg-muted">Nothing waits for a deploy.</p>

  const everyone = [...review.services, ...review.others]
  const chosen = everyone.filter((s) => !out.has(s.id))
  const submit = () => {
    // Once everything started the dialog is on its way out.
    if (chosen.length === 0 || deploy.isPending || deploy.started) return
    deploy.run({ services: chosen.map((s) => s.id), message: note?.trim() || undefined }, onClose)
  }
  const choose = (id: string) =>
    everyone.length > 1 && mayDeploy
      ? { on: !out.has(id), toggle: () => setOut((was) => new Set(was.has(id) ? [...was].filter((x) => x !== id) : [...was, id])) }
      : undefined
  const undo = discardAll(review)
  const column = mayDeploy && undo.count > 0

  return (
    <>
      <Form onSend={submit}>
        <div className="flex flex-col gap-7">
          {review.services.map((s) => (
            <Part
              key={s.id}
              title={alone ? undefined : s.name}
              label={s.name}
              rows={s.rows}
              choice={choose(s.id)}
              back={mayDeploy ? (row) => ({ busy: back.busy.has(`${s.id}:${row.id}`), run: () => back.run(s.id, row) }) : undefined}
              column={column}
            />
          ))}
          {review.shared.length > 0 && (
            <Part
              title={
                <Link
                  to="/projects/$projectId/settings/$pane"
                  params={{ projectId, pane: 'variables' }}
                  search={{ env: environmentId }}
                  className="inline-flex items-center gap-1 rounded-xs hover:text-fg-muted"
                >
                  Shared Variables
                  <ChevronRight aria-hidden className="size-4 text-fg-subtle" />
                </Link>
              }
              label="Shared Variables"
              rows={review.shared}
              column={column}
            />
          )}
          {/* The services that only get the shared ones. */}
          {!alone && review.others.length > 0 && (
            <div className="flex flex-col">
              {review.others.map((s) => (
                <Part key={s.id} title={s.name} label={s.name} rows={[]} choice={choose(s.id)} />
              ))}
            </div>
          )}
        </div>
        {mayDeploy && (
          <DialogFooter
            over={
              <>
                <Wanted wants={chosen.length === 0 && 'Choose what to deploy'} />
                <Problems says={back.problems.length > 0 ? back.problems : deploy.problems} />
                {note !== undefined && (
                  <div className="animate-expand">
                    <Input autoFocus aria-label="Note" placeholder="What is this deploy for?" maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
                  </div>
                )}
              </>
            }
            aside={
              undo.count > 0 && (
                <Button variant="ghost" className="-ml-4" onClick={() => setDiscarding(true)}>
                  Discard All…
                </Button>
              )
            }
          >
            {note === undefined && (
              <Button variant="ghost" onClick={() => setNote('')}>
                Add Note
              </Button>
            )}
            <Button type="submit" variant="primary" loading={deploy.isPending}>
              Deploy
            </Button>
          </DialogFooter>
        )}
      </Form>
      {/* Outside the form: its own answer is not a Deploy. */}
      <ConfirmDialog
        open={discarding}
        onOpenChange={setDiscarding}
        title={`Discard ${pluralize(undo.count, 'Change')}?`}
        description={whatDiscardDoes(undo, review)}
        confirmLabel="Discard"
        danger
        loading={back.all}
        onConfirm={() => void back.runAll(undo.undo).then(() => setDiscarding(false))}
      />
    </>
  )
}

/** "api and web go back to what runs now. Shared variables stay." */
function whatDiscardDoes({ undo, kept }: ReturnType<typeof discardAll>, review: Review) {
  const list = (names: string[]) => new Intl.ListFormat('en').format(names)
  const own = kept.filter((name) => !review.shared.some((r) => r.name === name))
  return [
    `${undo.length > 4 ? `${undo.length} services` : list(undo.map((s) => s.name))} ${undo.length > 1 ? 'go' : 'goes'} back to what runs now.`,
    review.shared.length > 0 && 'Shared variables stay.',
    own.length > 0 && `${own.length > 2 ? `The other ${own.length}` : list(own)} cannot be discarded.`,
  ]
    .filter(Boolean)
    .join(' ')
}

interface PutBack {
  busy: boolean
  /** Whether the press was taken. */
  run: () => boolean
}

/** One service, or what its services share: its name, who changed it and when, and the changes. */
function Part({
  title,
  label,
  rows,
  choice,
  back,
  column,
}: {
  /** Absent where the dialog's own title says it, and who made the changes. */
  title?: ReactNode
  label: string
  rows: ReviewRow[]
  /** Whether it is deployed with the rest, where there is more than one. */
  choice?: { on: boolean; toggle: () => void }
  back?: (row: ReviewRow) => PutBack
  /** Keeps room for Put Back in every row, so what they say ends in one line. */
  column?: boolean
}) {
  const author = authorOf(rows)
  const name = <h3 className="min-w-0 flex-1 truncate text-lead font-semibold">{title}</h3>
  return (
    <section aria-label={label}>
      {title && (
        <header className="flex min-h-9 items-center gap-4">
          {choice ? (
            <button
              type="button"
              role="checkbox"
              aria-checked={choice.on}
              aria-label={`Deploy ${label}`}
              onClick={choice.toggle}
              className="flex min-h-9 min-w-0 flex-1 items-center gap-3 rounded-xs text-left"
            >
              <CheckboxMark checked={choice.on} />
              {name}
            </button>
          ) : (
            name
          )}
          {author && (
            <span className="max-w-1/2 truncate text-caption text-fg-muted">
              <Author {...author} />
            </span>
          )}
        </header>
      )}
      <ul
        className={cn('transition-opacity', choice && 'pl-7.5', choice && !choice.on && 'opacity-40')}
        // Enter held down stays with the one change it was pressed on.
        onKeyDown={(e) => e.repeat && e.key === 'Enter' && e.preventDefault()}
      >
        {rows.map((row) => (
          <Change key={row.id} row={row} signed={row.by !== author?.by} back={row.undo && back?.(row)} column={column} />
        ))}
      </ul>
    </section>
  )
}

function Author({ by, at }: { by: string; at?: string }) {
  return (
    <span title={at && absoluteTime(at)}>
      {by}
      {at && `, ${relativeTime(at)}`}
    </span>
  )
}

/** A change: its name, then what it was and will be. What does not fit beside the name goes under it. */
function Change({ row, signed, back, column }: { row: ReviewRow; signed: boolean; back?: PutBack; column?: boolean }) {
  return (
    <li className={cn('grid transition-[grid-template-rows,opacity] duration-press', back?.busy ? 'grid-rows-[0fr] opacity-0' : 'grid-rows-[1fr]')}>
      <div className="min-h-0 overflow-hidden border-t border-border [li:first-child>&]:border-t-0">
        <div className="flex min-h-11 items-start gap-2 text-body">
          <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-6 gap-y-0.5 py-2.75">
            <span title={row.by && [row.by, row.at && absoluteTime(row.at)].filter(Boolean).join(', ')} className={cn('max-w-full grow wrap-anywhere', row.variable && 'font-mono text-caption')}>
              {row.name}
            </span>
            {row.values ? <Values {...row.values} /> : <span className="shrink-0 text-fg-muted">{row.word}</span>}
            {signed && row.by && (
              <span className="basis-full text-caption text-fg-muted">
                <Author by={row.by} at={row.at} />
              </span>
            )}
          </div>
          {column && (
            <span className="mt-1.5 -mr-2 size-8 shrink-0">
              {back && (
                <IconButton
                  label="Put Back"
                  size="sm"
                  disabled={back.busy}
                  onClick={(e) => {
                    if (back.run() && e.detail === 0) goOn(e.currentTarget)
                  }}
                >
                  <Undo2 className="size-4" />
                </IconButton>
              )}
            </span>
          )}
        </div>
      </div>
    </li>
  )
}

/** A row that is put back takes its button along: the keyboard goes on with the next one. */
function goOn(pressed: HTMLElement) {
  const all = [...(pressed.closest('form')?.querySelectorAll<HTMLElement>('li button:enabled') ?? [])]
  const at = all.indexOf(pressed)
  ;(all[at + 1] ?? all[at - 1])?.focus()
}

/** "1 → 3": what runs now, then what will, each on a line of its own where they are long. */
function Values({ now, next, unset, code, lang }: NonNullable<ReviewRow['values']>) {
  const say = (value: string | null, className: string) =>
    value === null ? unset : <span className={cn(code && 'font-mono text-caption', className)}>{lang ? <Code lang={lang}>{value}</Code> : value}</span>
  return (
    <span className="max-w-full text-fg-muted wrap-anywhere">
      <span className="inline-block max-w-full">
        {say(now, '')}
        <span aria-label="to" className="text-fg-subtle">
          {'\u00a0→\u00a0'}
        </span>
      </span>
      <span className="inline-block max-w-full">{say(next, 'text-fg')}</span>
    </span>
  )
}

/** The shape of what comes, once it takes long enough to be noticed. */
function Waiting() {
  return (
    <div className="flex animate-appear flex-col gap-3">
      <Skeleton className="h-5 w-32" />
      <Skeleton className="h-9" />
      <Skeleton className="h-9" />
    </div>
  )
}

/** Puts changes back, one or all. A row leaves when it is pressed, and returns if that fails. */
function usePutBack(projectId: string, environmentId: string, review: Review) {
  const { mutateAsync } = useDiscardSome(projectId, environmentId, { silent: true })
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())
  const [all, setAll] = useState(false)
  const [used, setUsed] = useState(false)
  const [problems, setProblems] = useState<string[]>([])
  const lastPress = useRef(0)
  // Gone from the list, so done: the same setting changed again is a new change.
  const listed = new Set(review.services.flatMap((s) => s.rows.map((r) => `${s.id}:${r.id}`)))
  if ([...busy].some((id) => !listed.has(id))) setBusy(new Set([...busy].filter((id) => listed.has(id))))
  return {
    busy,
    all,
    /** Whether anything was put back here. */
    used,
    problems,
    run: (serviceId: string, row: ReviewRow) => {
      // The next row slides under the pointer: the second half of a double click is not meant for it.
      if (Date.now() - lastPress.current < DOUBLE_CLICK) return false
      lastPress.current = Date.now()
      const id = `${serviceId}:${row.id}`
      setProblems([])
      setBusy((was) => new Set([...was, id]))
      mutateAsync({ serviceId, ...row.undo }).then(
        () => setUsed(true),
        (err: unknown) => {
          setBusy((was) => new Set([...was].filter((x) => x !== id)))
          setProblems([errorMessage(err)])
        },
      )
      return true
    },
    runAll: async (undo: ReturnType<typeof discardAll>['undo']) => {
      setProblems([])
      setAll(true)
      const done = await Promise.allSettled(undo.map(({ serviceId, keys, paths }) => mutateAsync({ serviceId, keys, paths })))
      setAll(false)
      setUsed(true)
      setProblems(done.flatMap((d, i) => (d.status === 'rejected' ? [`${undo[i].name}: ${errorMessage(d.reason)}`] : [])))
    },
  }
}

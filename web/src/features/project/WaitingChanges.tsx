import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { PopoverAnchor, PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'
import { focusPage } from '@/lib/focus'
import { pluralize } from '@/lib/format'
import { pendingChanges } from '@/lib/pending'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { useEnvironmentChanges } from '@/lib/queries'
import type { CanvasService } from '@/lib/types'
import { useCanDeploy } from '@/lib/workspace'
import { changesPill } from './changesPill'
import { useDeployWaiting } from './deployWaiting'
import { Problems } from './Problems'
import { isInStep, reviewOf } from './review'
import { ReviewChangesDialog } from './ReviewChangesDialog'

/**
 * What waits for a deploy (experience.md, "Change"): how many changes, and the two things to do about
 * them. The same pill on the map and in a service, where it is for that service alone.
 */
export function WaitingChanges({
  projectId,
  environmentId,
  services,
  service,
  edited,
  hidden,
  onDeployed,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
  /** The one that is open. */
  service?: CanvasService
  /** It was edited here, and has no deployment to tell what is different. */
  edited?: boolean
  /** Something lies over what the pill is about. */
  hidden?: boolean
  onDeployed?: () => void
}) {
  const mayDeploy = useCanDeploy(projectId)
  const deploy = useDeployWaiting(projectId, environmentId, onDeployed)
  const [review, setReview] = useState(false)
  const waiting = services.filter((s) => pendingChanges(s).any && (!service || s.service.id === service.service.id))
  const count = useCount(projectId, environmentId, waiting)
  const ids = waiting.length > 0 ? waiting.map((s) => s.service.id) : edited && service ? [service.service.id] : []
  const says = waiting.length > 0 ? count && pluralize(count, 'change') : ids.length > 0 && 'Not deployed yet'

  // It leaves with what was on it.
  const now =
    says && !hidden
      ? {
          says,
          review: waiting.length > 0,
          // What just failed as it is would fail again: the next edit brings Deploy back, and Review has it still.
          deploy: mayDeploy && !(waiting.length > 0 && waiting.every((s) => s.justFailed)),
        }
      : undefined
  const [shown, setShown] = useState(now)
  if (now && (now.says !== shown?.says || now.review !== shown.review || now.deploy !== shown.deploy)) setShown(now)
  const leaves = !now

  const run = () => deploy.run({ services: ids })
  // Whoever pressed Deploy goes on in the page once the pill leaves with its button.
  const pill = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (leaves && pill.current && (document.activeElement === document.body || pill.current.contains(document.activeElement))) focusPage()
  }, [leaves])
  // Shift and Enter deploy what waits, from anywhere but a field.
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== 'Enter' || !e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return
    if (!now?.deploy || deploy.isPending || isTypingTarget(e.target) || overlayOpen()) return
    e.preventDefault()
    run()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <>
      {shown && (
        <PopoverRoot open={deploy.problems.length > 0 && !leaves} onOpenChange={(open) => !open && deploy.forget()}>
          <PopoverAnchor asChild>
            <div ref={pill} className={cn(changesPill, leaves && 'animate-sink')} onAnimationEnd={(e) => leaves && e.target === e.currentTarget && setShown(undefined)}>
              {/* On its way out it still takes what is pressed on it, so that nothing under it is. */}
              <div inert={leaves} className="contents">
                <span aria-hidden className="size-2 shrink-0 rounded-full bg-change" />
                <span role="status" className="mr-3 ml-1.5 truncate font-medium tabular-nums">
                  {shown.says}
                </span>
                {shown.review && (
                  <Button variant="ghost" size="sm" onClick={() => setReview(true)}>
                    Review
                  </Button>
                )}
                {shown.deploy && (
                  <Tooltip content="Deploy ⇧↵">
                    <PopoverTrigger asChild>
                      <Button
                        variant="primary"
                        size="sm"
                        loading={deploy.isPending}
                        // What it opens is only why it did not work.
                        aria-haspopup={undefined}
                        aria-expanded={undefined}
                        aria-keyshortcuts="Shift+Enter"
                        onClick={run}
                      >
                        Deploy
                      </Button>
                    </PopoverTrigger>
                  </Tooltip>
                )}
              </div>
            </div>
          </PopoverAnchor>
          <PopoverContent side="top" align="center" focusPanel label="Why it did not deploy" className="w-auto max-w-80 px-5 py-4">
            <Problems says={deploy.problems} />
          </PopoverContent>
        </PopoverRoot>
      )}
      <ReviewChangesDialog
        open={review}
        onOpenChange={setReview}
        projectId={projectId}
        environmentId={environmentId}
        serviceId={service?.service.id}
        onDeployed={onDeployed}
      />
    </>
  )
}

/**
 * How many changes wait, counted as Review lists them: a shared variable is one, whoever uses it.
 * Undefined until it is known, and the last number while a newer one is on its way.
 */
function useCount(projectId: string, environmentId: string, waiting: CanvasService[]): number | undefined {
  const { data, isError, isFetching, refetch } = useEnvironmentChanges(projectId, environmentId, waiting.length > 0)
  const listed = data?.services.filter((e) => waiting.some((w) => w.service.id === e.service.id)) ?? []
  const inStep = isInStep(waiting, listed)
  const told = waiting.map((w) => `${w.service.id}:${w.changes}`).join()
  const catchUp = useEffectEvent(() => {
    if (told && !inStep) void refetch()
  })
  useEffect(() => catchUp(), [told])

  const [last, setLast] = useState<number>()
  const now = !told
    ? undefined
    : inStep || (data && !isFetching)
      ? reviewOf(listed).count
      : isError
        ? waiting.reduce((n, w) => n + pendingChanges(w).count, 0)
        : last
  if (now !== last) setLast(now)
  return now
}

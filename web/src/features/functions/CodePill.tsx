import { useState } from 'react'
import { Dot } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'
import { pluralize, stopwatch } from '@/lib/format'
import { modKey } from '@/lib/platform'
import { useNow } from '@/lib/useNow'
import { changesPill } from '../project/changesPill'
import { reasonOf, runningSince, wordOf } from '../service/deployment'
import type { ServiceContext } from '../service/ServicePage'
import { useOpenLog, type Flight } from './flight'

/**
 * What waits for a deploy, in the words and at the place it has everywhere (experience.md, "Change").
 * The pill that was pressed then says how the deployment goes, and leaves when it is live.
 */
export function CodePill({
  ctx,
  flight: { d, up },
  changed,
  clashes,
  onCompare,
  unborn,
  saving,
  onDeploy,
  onDiscard,
}: {
  ctx: ServiceContext
  flight: Flight
  changed: number
  /** Files somebody else saved while they were changed here. */
  clashes: string[]
  onCompare: () => void
  /** It was never deployed. */
  unborn: boolean
  saving: boolean
  onDeploy: () => void
  onDiscard: () => void
}) {
  const openLog = useOpenLog(ctx)
  const now = useNow(up ? 1000 : null)
  const waits = changed > 0 ? `${pluralize(changed, 'file')} changed` : unborn && !d ? 'Not deployed yet' : ''
  // It keeps its words until what it started is on its way.
  const [said, setSaid] = useState('')
  if (waits && waits !== said) setSaid(waits)

  if (clashes.length > 0) {
    return (
      <div data-first className={changesPill}>
        <Dot tone="warning" />
        <span role="status" className="mr-3 ml-1.5 truncate font-medium">
          Changed meanwhile
        </span>
        <Button variant="primary" size="sm" onClick={onCompare}>
          Compare
        </Button>
      </div>
    )
  }
  if (waits || saving) {
    return (
      <div data-first className={changesPill}>
        <Dot tone="change" />
        <span role="status" className="mr-3 ml-1.5 truncate font-medium tabular-nums">
          {waits || said}
        </span>
        {/* Until it is on its way the pill keeps its width. */}
        {(changed > 0 || (saving && !unborn)) && (
          <Button variant="ghost" size="sm" disabled={saving} onClick={onDiscard}>
            Discard
          </Button>
        )}
        <Tooltip content={`Deploy ${modKey}S`}>
          <Button variant="primary" size="sm" loading={saving} onClick={onDeploy}>
            Deploy
          </Button>
        </Tooltip>
      </div>
    )
  }
  if (!d) return null

  const live = d.status === 'active'
  const failed = !up && !live
  return (
    <div data-first className={cn(changesPill, 'min-h-11', live && 'pr-5')}>
      {live ? <DrawnCheck className="size-4 shrink-0 text-success" /> : <Dot tone={failed ? 'danger' : 'warning'} className={cn(up && 'animate-pulse-dot')} />}
      <span role="status" title={failed ? (reasonOf(d) ?? undefined) : undefined} className={cn('ml-1.5 truncate font-medium', !live && 'mr-3')}>
        {failed ? reasonOf(d) : live || !['queued', 'building', 'deploying'].includes(d.status) ? wordOf(d).label : 'Deploying'}
      </span>
      {up && <span className="-ml-2 mr-2 min-w-[4ch] shrink-0 text-fg-muted tabular-nums">{stopwatch(now - runningSince(d))}</span>}
      {!live && (
        <Button variant="ghost" size="sm" onClick={() => openLog(d.id)}>
          View Log
        </Button>
      )}
    </div>
  )
}

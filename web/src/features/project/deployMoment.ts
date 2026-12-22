import { useEffect, useState, useSyncExternalStore } from 'react'
import type { CanvasService } from '@/lib/types'
import { cardLine, outcomeOf } from './cardLine'

/** A deploy as its card shows it: while it is at work, and for a moment after, so its end is seen. */
export interface Moment {
  deploymentId: string
  phase: 'work' | 'live' | 'held' | 'failed' | 'gone'
}

/** How long an end stays: the words and the check of a good one, the light of one that came to nothing, and either's way out. */
const LASTS = { live: 6000, held: 4800, failed: 4800, gone: 320 }

/** The deployment that is being worked on. One that waits for the checks stands still, so it is none. */
const atWork = ({ state, next, deployment }: CanvasService) => (state?.doing && state.doing !== 'waiting' ? (next ?? deployment)?.id : undefined)

/** What the card shows next. An end that comes while nobody looks at the page waits until somebody does. */
export function nextMoment(now: Moment | null, item: CanvasService, seen: boolean): Moment | null {
  const id = atWork(item)
  if (id) return now?.phase === 'work' && now.deploymentId === id ? now : { deploymentId: id, phase: 'work' }
  if (now?.phase === 'work' && seen) return { ...now, phase: outcomeOf(item, now.deploymentId) ?? 'gone' }
  // It went live and broke at once: that is what there is to say.
  if (now?.phase === 'live' && cardLine(item)?.tone === 'danger') return { ...now, phase: 'gone' }
  return now
}

const onVisibility = (tell: () => void) => {
  document.addEventListener('visibilitychange', tell)
  return () => document.removeEventListener('visibilitychange', tell)
}

export function useDeployMoment(item: CanvasService): Moment | null {
  const seen = useSyncExternalStore(onVisibility, () => !document.hidden)
  const [kept, setKept] = useState<Moment | null>(null)
  const moment = nextMoment(kept, item, seen)
  if (moment !== kept) setKept(moment)
  useEffect(() => {
    if (!moment || moment.phase === 'work') return
    const { deploymentId, phase } = moment
    const t = setTimeout(() => setKept(phase === 'live' ? { deploymentId, phase: 'gone' } : null), LASTS[phase])
    return () => clearTimeout(t)
  }, [moment])
  return moment
}

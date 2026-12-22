import { openHost, primaryDomain } from '@/lib/domainState'
import { duration, pluralize } from '@/lib/format'
import { pendingChanges } from '@/lib/pending'
import { serves, serviceWord } from '@/lib/status'
import type { CanvasService, Deployment } from '@/lib/types'

/** What a card says under its name: one thing, the most important to know about the service now. */
export interface CardLine {
  text: string
  tone: 'work' | 'done' | 'danger' | 'warning' | 'change' | 'quiet'
  /** The time runs beside it, from this moment on. */
  since?: string
}

/** A reason up to its first full stop, as the server cuts it (firstSentence in internal/server/state.go). */
export function firstSentence(reason: string | null | undefined): string {
  const line = (reason ?? '').trim().split('\n')[0]
  const stop = line.indexOf('. ')
  return (stop < 0 ? line : line.slice(0, stop)).trim().replace(/\.$/, '')
}

/** Why a deployment failed, short enough for a card, or '' when nobody said. */
export function reasonOf(d: Pick<Deployment, 'statusDetail'> | null | undefined): string {
  const said = firstSentence(d?.statusDetail).replace(/^((deployment failed|container was killed): )+/, '')
  if (/\bout of memory$/i.test(said)) return 'It ran out of memory'
  if (/^build failed\b/i.test(said)) return 'The build failed'
  return said.charAt(0).toUpperCase() + said.slice(1)
}

/** When the work on a deployment began: with its build, or, where nothing is built, when it was asked for. */
const began = (d: Deployment) => d.buildStartedAt ?? d.createdAt

/**
 * What the service is doing, what is wrong with it, what a person should see to, what waits for a
 * deploy, how it is reached: the first of these there is. A healthy one without an address says nothing.
 */
export function cardLine(item: CanvasService): CardLine | null {
  const { state } = item
  const word = serviceWord(state)
  if (word.busy) {
    const d = item.next ?? item.deployment
    // A deploy that waits for its turn or for the checks has nothing to time yet.
    const runs = state.doing === 'building' || state.doing === 'deploying' || state.doing === 'moving'
    return { text: word.label, tone: 'work', since: runs && d ? began(d) : undefined }
  }
  if (state?.is === 'down') {
    const oom = item.replicas?.some((r) => r.oomKilled)
    return { text: (oom ? 'It ran out of memory' : reasonOf(item.deployment)) || word.label, tone: 'danger' }
  }
  if (state?.lastFailed) return { text: reasonOf(item.failed) || 'Last deploy failed', tone: 'danger' }
  const need = item.attention?.[0]
  if (need) return { text: need.title, tone: 'warning' }
  const pending = pendingChanges(item)
  if (pending.any) return { text: pluralize(pending.count, 'change'), tone: 'change' }
  // One that rests answers, but says why it takes a moment.
  if (!serves(state) || state.is === 'asleep' || state.is === 'idle') return { text: word.label, tone: 'quiet' }
  const domain = primaryDomain(item.domains) ?? item.domains[0]
  return domain ? { text: openHost(domain), tone: 'quiet' } : null
}

/** What a deploy a card was showing at work came to; null when it was cancelled, or another took its place. */
export function outcomeOf(item: CanvasService, deploymentId: string): 'live' | 'failed' | null {
  if (item.failed?.id === deploymentId) return 'failed'
  if (item.deployment?.id !== deploymentId) return null
  const { status } = item.deployment
  return status === 'active' ? 'live' : status === 'failed' || status === 'crashed' ? 'failed' : null
}

/** "Live · 1 min 12 s": said for a moment after a deploy went well. */
export function liveLine(d: Deployment | null): CardLine {
  const took = d?.liveAt ? Date.parse(d.liveAt) - Date.parse(began(d)) : NaN
  return { text: took > 0 ? `Live · ${duration(took)}` : 'Live', tone: 'done' }
}

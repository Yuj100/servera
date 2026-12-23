import type { HomeInfo, HomeMove, NodeName } from '@/lib/types'
import type { StepState } from '@/features/settings/updates/Steps'

/** The part of a server's address (#move-servera) that asks whether Servera moves there. */
export const MOVE_HOME = 'move-servera'

export const moving = (h: HomeInfo | undefined) => h?.move?.state === 'running'

/** It can be called off until Servera steps aside: the server says no after that. */
export const cancellable = (m: HomeMove) => m.state === 'running' && ['check', 'prepare', 'hold'].includes(m.step)

const DAY = 24 * 3_600_000

/** A move that did not come through is told where it was going, for a day. */
export const failedLately = (m: HomeMove, now = Date.now()) => m.state === 'failed' && !!m.endedAt && now - Date.parse(m.endedAt) < DAY

export interface MoveStep {
  name: string
  state: StepState
  value?: string
  note?: string
}

const about = (seconds: number) => (seconds < 90 ? `about ${Math.max(5, Math.ceil(seconds / 5) * 5)} seconds` : `about ${Math.round(seconds / 60)} minutes`)

/**
 * A move of Servera itself in three steps: everything is copied while it runs, it changes over, and the
 * server it was on becomes one like the others. `away`: it does not answer now, as while it changes over.
 */
export function moveSteps(m: HomeMove, away = false): MoveStep[] {
  const at = m.state === 'done' ? 3 : m.step === 'follow' || m.step === 'done' ? 2 : away || m.step === 'switch' || m.step === 'start' ? 1 : 0
  const state = (i: number): StepState => (i < at ? 'done' : i === at ? 'now' : 'later')
  const waits = at === 0 && !!m.waitsFor?.length
  return [
    { name: 'Copy everything', state: state(0), value: at === 0 && m.percent ? `${m.percent}%` : undefined, note: waits ? `Waits for ${m.waitsFor!.join(', ')}` : at === 0 ? m.detail : undefined },
    { name: `Start on ${m.toName}`, state: state(1), note: at === 1 ? 'Servera answers again in a moment' : at === 0 && m.expectedSeconds ? `Servera is away for ${about(m.expectedSeconds)}` : undefined },
    { name: `Connect ${m.fromName}`, state: state(2) },
  ]
}

/** A private installation whose home moves to a server on the internet is open from then on. */
export const opensTo = (door: string | undefined, url: string | undefined) => (door === 'none' && url ? url.replace(/^https?:\/\//, '') : undefined)

/** What still leads through the server that was the home, in one line. */
export function addressNote(a: NonNullable<HomeInfo['address']>): string {
  if (a.problem) return a.problem
  if (a.step === 'tunnel') return 'Its tunnel is moving.'
  return a.step === 'pointed' ? 'The address leads here now. The old way closes in a few minutes.' : 'The address moves once its certificate is here.'
}

export const kinds: Record<NodeName['kind'], string> = { dashboard: 'The dashboard', apps: 'Generated addresses', domain: 'A domain', databases: 'Databases from outside' }

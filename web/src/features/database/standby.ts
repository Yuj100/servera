// What the standby of a database says about itself (ADR 0032) and about taking over (ADR 0033).
import { bytes, relativeTime } from '@/lib/format'
import type { StandbyStatus, TakeoverView } from '@/lib/types'
import { sentence } from './format'

export interface Says {
  /** Beside its name, in grey. */
  value: string
  busy?: boolean
  /** Under it, when something is wrong. */
  problem?: string
}

export function standbySays(s: StandbyStatus): Says {
  const on = s.node ?? 'another server'
  // Nothing is left to follow; what to do about that is said first on the page.
  if (s.primaryLost) return { value: `On ${on}` }
  switch (s.state) {
    case 'none':
      return { value: 'None' }
    case 'copying':
      return { value: `Copying to ${on}`, busy: true }
    case 'disconnected':
      return { value: `On ${on}`, problem: 'It is not connected, so it no longer follows the database.' }
    case 'needs-copy':
      return { value: `On ${on}`, problem: 'It fell too far behind. Remove it and add it again: it is copied anew.' }
    case 'streaming':
      if (s.sync === 'sync') return { value: `In sync on ${on}` }
  }
  return { value: `Catching up on ${on}${s.lagBytes > 0 ? ` · ${bytes(s.lagBytes)} behind` : ''}`, busy: true }
}

const and = (names: string[]) => (names.length < 2 ? names.join() : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`)

/** Who decides together that the database's server is lost. */
export const votersOf = (t: TakeoverView): string | undefined => (t.automatic && t.voters.length > 0 ? `${and(t.voters.map((v) => v.name))} decide together that the server is lost.` : undefined)

/** What keeps it from taking over by itself, or from being turned on. Nothing when it is ready. */
export function takeoverSays(t: TakeoverView, now: number): { text: string; warning: boolean } | undefined {
  if (!t.automatic) return !t.available && t.reason ? { text: `${sentence(t.reason)}.`, warning: false } : undefined
  if (!t.fresh) {
    const last = t.readAt ? ` for ${relativeTime(t.readAt, now).replace(/ ago$/, '')}` : ''
    return { text: `Most of the servers that decide cannot be reached from here${last}. They still decide among themselves.`, warning: true }
  }
  if (t.mode !== 'sync') return { text: 'Not ready: the standby has to catch up first.', warning: true }
  const away = t.voters.filter((v) => !v.voting).map((v) => v.name)
  if (away.length > 0) return { text: `${and(away)} cannot vote.`, warning: true }
  if (t.fenced?.length) return { text: `${and(t.fenced)} stopped its copy after it was cut off or replaced.`, warning: false }
  return undefined
}

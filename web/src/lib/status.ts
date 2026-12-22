// Presentation of deployment and backup states.
import type { DeploymentStatus, ServiceState } from './types'
import { deploymentWords, serviceWords, type Tone, type Word } from './words'

export type { Tone }
export type StatusInfo = Word

const unknown = (label: string): Word => ({ label, tone: 'neutral', busy: false })

/** A deployment in one word: "Building", "Live", "Failed". */
export function deploymentStatusInfo(status: DeploymentStatus | string | undefined | null): Word {
  if (!status) return serviceWords.none
  return deploymentWords[status] ?? unknown(status)
}

/**
 * What a deployment was held back for (ADR 0105), from the sentence it ended with: "/checkout answers 500
 * on the new version". Null when it was not.
 */
export function heldFor(statusDetail: string | null | undefined): string | null {
  const m = /^Not switched: ([\s\S]+?)\.?(?: Visitors still have the version before\.)?$/.exec(statusDetail ?? '')
  return m && m[1]
}

/**
 * A service in one word (ADR 0101): what the server says it is, or what a newer deployment is doing
 * while one is on its way. No screen works this out for itself.
 */
export function serviceWord(s: ServiceState | undefined): Word {
  if (!s) return serviceWords.none
  if (s.doing) return deploymentWords[s.doing] ?? unknown(s.doing)
  return serviceWords[s.is] ?? unknown(s.is)
}

/** Visitors, or whoever uses it, get an answer. */
export const serves = (s: ServiceState | undefined): boolean => !!s && ['online', 'scheduled', 'idle', 'asleep'].includes(s.is)

export function isInProgress(status: string): boolean {
  return status === 'waiting' || status === 'moving' || status === 'queued' || status === 'building' || status === 'deploying'
}

const unit: Record<string, number> = { bytes: 1, B: 1, KB: 1024, MB: 1024 ** 2, GB: 1024 ** 3, TB: 1024 ** 4 }

/**
 * How far a move's copy got, from its step ("Copying the data to mac: 72 MB of 118 MB", ADR 0090):
 * 0 to 1, or null when the step says no amounts.
 */
export function moveProgress(detail: string | undefined | null): number | null {
  const m = /([\d.]+) (bytes|[KMGT]?B) of ([\d.]+) (bytes|[KMGT]?B)/.exec(detail ?? '')
  if (!m) return null
  const done = Number(m[1]) * unit[m[2]]
  const total = Number(m[3]) * unit[m[4]]
  return total > 0 ? Math.min(1, done / total) : null
}

export const toneText: Record<Tone, string> = {
  success: 'text-success',
  warning: 'text-warning',
  danger: 'text-danger',
  neutral: 'text-fg-muted',
}

export const toneBg: Record<Tone, string> = {
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  neutral: 'bg-fg-subtle',
}

export const toneSoft: Record<Tone, string> = {
  success: 'bg-success-soft text-success',
  warning: 'bg-warning-soft text-warning',
  danger: 'bg-danger-soft text-danger',
  neutral: 'bg-surface-3 text-fg-muted',
}

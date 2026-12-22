// Presentation of deployment and backup states.
import type { Deployment, DeploymentStatus, ServiceState } from './types'
import { deploymentWords, lastFailedWord, lastHeldWord, serviceWords, type Tone, type Word } from './words'

export type { Tone }
export type StatusInfo = Word

const unknown = (label: string): Word => ({ label, tone: 'neutral', busy: false })

/** A deployment in one word: "Building", "Live", "Failed". */
export function deploymentStatusInfo(status: DeploymentStatus | string | undefined | null): Word {
  if (!status) return serviceWords.none
  return deploymentWords[status] ?? unknown(status)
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

/** What stands beside the word when the newest deployment failed, or was held back, and an older one still serves. */
export const serviceNote = (s: ServiceState | undefined): Word | null =>
  !s?.lastFailed || s.doing ? null : s.lastHeld ? lastHeldWord : lastFailedWord

/** Visitors, or whoever uses it, get an answer. */
export const serves = (s: ServiceState | undefined): boolean => !!s && ['online', 'scheduled', 'idle', 'asleep'].includes(s.is)

export function isInProgress(status: string): boolean {
  return status === 'waiting' || status === 'moving' || status === 'queued' || status === 'building' || status === 'deploying'
}

/**
 * Why a deployment is where it is, when that is worth a line: why it failed, what it waits for,
 * why it was skipped. Danger only for a failure.
 */
export function deploymentReason(d: Pick<Deployment, 'status' | 'statusDetail'>): { text: string; danger: boolean } | null {
  if (!d.statusDetail) return null
  if (d.status === 'failed' || d.status === 'crashed') return { text: d.statusDetail, danger: true }
  if (d.status === 'skipped') return { text: d.statusDetail, danger: d.statusDetail.startsWith('CI failed') }
  if (d.status === 'waiting' || d.status === 'moving') return { text: d.statusDetail, danger: false }
  return null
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

export function backupStatusInfo(status: string): Word {
  switch (status) {
    case 'succeeded':
      return { label: 'Healthy', tone: 'success', busy: false }
    case 'failed':
      return { label: 'Failed', tone: 'danger', busy: false }
    case 'running':
    case 'pending':
      return { label: 'Backing Up', tone: 'warning', busy: true }
    default:
      return unknown(status)
  }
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

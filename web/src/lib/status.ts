// Presentation of deployment and backup states.
import type { Deployment, DeploymentStatus } from './types'

export type Tone = 'success' | 'warning' | 'danger' | 'info' | 'neutral'

export interface StatusInfo {
  label: string
  tone: Tone
  /** True while work is in progress (animated indicator). */
  busy: boolean
}

const deploymentStatus: Record<DeploymentStatus, StatusInfo> = {
  waiting: { label: 'Waiting', tone: 'info', busy: true },
  moving: { label: 'Moving', tone: 'info', busy: true },
  queued: { label: 'Queued', tone: 'warning', busy: true },
  building: { label: 'Building', tone: 'warning', busy: true },
  deploying: { label: 'Deploying', tone: 'warning', busy: true },
  active: { label: 'Running', tone: 'success', busy: false },
  failed: { label: 'Failed', tone: 'danger', busy: false },
  crashed: { label: 'Crashed', tone: 'danger', busy: false },
  removed: { label: 'Removed', tone: 'neutral', busy: false },
  cancelled: { label: 'Cancelled', tone: 'neutral', busy: false },
  skipped: { label: 'Skipped', tone: 'neutral', busy: false },
}

export function deploymentStatusInfo(status: DeploymentStatus | string | undefined | null): StatusInfo {
  if (!status) return { label: 'No deploys', tone: 'neutral', busy: false }
  return deploymentStatus[status as DeploymentStatus] ?? { label: status, tone: 'neutral', busy: false }
}

/**
 * Canvas label: a removed latest deployment means the service is offline. A cron job's live
 * deployment is its schedule, not something running.
 */
export function serviceStatusInfo(d: Deployment | null, cron = false, asleep = false, idle = false): StatusInfo {
  if (!d) return { label: 'Not deployed', tone: 'neutral', busy: false }
  if (d.status === 'removed') return { label: 'Stopped', tone: 'neutral', busy: false }
  // A preview's app nobody asked for in a while: its first request wakes it (ADR 0066).
  if (asleep && d.status === 'active') return { label: 'Asleep', tone: 'neutral', busy: false }
  // A serverless function with nothing running: its next request starts it (ADR 0067).
  if (idle && d.status === 'active') return { label: 'Idle', tone: 'neutral', busy: false }
  if (cron && d.status === 'active') return { label: 'Scheduled', tone: 'success', busy: false }
  return deploymentStatusInfo(d.status)
}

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

const unit: Record<string, number> = { bytes: 1, KB: 1024, MB: 1024 ** 2, GB: 1024 ** 3 }

/**
 * How far a move's copy got, from its step ("Copying the data to mac: 72.1 MB of 118.0 MB", ADR 0090):
 * 0 to 1, or null when the step says no amounts.
 */
export function moveProgress(detail: string | undefined | null): number | null {
  const m = /([\d.]+) (bytes|KB|MB|GB) of ([\d.]+) (bytes|KB|MB|GB)/.exec(detail ?? '')
  if (!m) return null
  const done = Number(m[1]) * unit[m[2]]
  const total = Number(m[3]) * unit[m[4]]
  return total > 0 ? Math.min(1, done / total) : null
}

export function backupStatusInfo(status: string): StatusInfo {
  switch (status) {
    case 'succeeded':
      return { label: 'Succeeded', tone: 'success', busy: false }
    case 'failed':
      return { label: 'Failed', tone: 'danger', busy: false }
    case 'running':
      return { label: 'Running', tone: 'info', busy: true }
    case 'pending':
      return { label: 'Pending', tone: 'neutral', busy: true }
    default:
      return { label: status, tone: 'neutral', busy: false }
  }
}

export const toneText: Record<Tone, string> = {
  success: 'text-success',
  warning: 'text-warning',
  danger: 'text-danger',
  info: 'text-info',
  neutral: 'text-fg-muted',
}

export const toneBg: Record<Tone, string> = {
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  info: 'bg-info',
  neutral: 'bg-fg-subtle',
}

export const toneSoft: Record<Tone, string> = {
  success: 'bg-success-soft text-success',
  warning: 'bg-warning-soft text-warning',
  danger: 'bg-danger-soft text-danger',
  info: 'bg-info-soft text-info',
  neutral: 'bg-surface-3 text-fg-muted',
}

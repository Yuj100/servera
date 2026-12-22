import type { ProjectListItem } from '@/lib/types'

export interface ProjectNote {
  tone: 'success' | 'warning' | 'danger' | 'neutral'
  /** Words, only when there is something to say. */
  text?: string
  /** What the dot alone means, for a screen reader and on hover. */
  label: string
  busy?: boolean
}

const FAILED = ['failed', 'crashed']
const BUSY = ['queued', 'building', 'deploying', 'waiting', 'moving']

/**
 * How a project is, in as few words as possible: nothing when it is well, else what is wrong or under
 * way and where. The environment is named when there is more than one to mix up.
 */
export function projectNote(p: Pick<ProjectListItem, 'environments' | 'preview'>): ProjectNote {
  const envs = p.environments ?? []
  const services = p.preview ?? []
  const worst = [...envs].sort((a, b) => b.failing - a.failing || b.deploying - a.deploying)[0]
  const at = worst && (worst.failing || worst.deploying) ? worst : envs[0]
  if (!at || at.services === 0) return { tone: 'neutral', label: 'Empty' }
  const named = (states: string[]) => {
    const hit = services.filter((s) => states.includes(s.status))
    return hit.length === 1 ? hit[0].name : undefined
  }
  const where = envs.length > 1 && at !== envs[0] ? ` in ${at.name}` : ''
  if (at.failing) {
    const name = named(FAILED)
    return { tone: 'danger', label: 'Down', text: (at.failing === 1 ? `${name ?? '1 service'} is down` : `${at.failing} are down`) + where }
  }
  if (at.deploying) {
    const name = named(BUSY)
    return { tone: 'warning', label: 'Deploying', busy: true, text: (at.deploying === 1 ? `${name ?? '1 service'} is deploying` : `${at.deploying} are deploying`) + where }
  }
  if (at.running === 0) return { tone: 'neutral', label: 'Stopped' }
  return { tone: 'success', label: at.running < at.services ? `${at.running} of ${at.services} online` : 'Online' }
}

import { settingLabel, settingValue } from '@/lib/changes'
import { shortSha } from '@/lib/format'
import { deploymentStatusInfo, heldFor, isInProgress } from '@/lib/status'
import { triggerName } from '@/lib/triggers'
import type { ActivityEntry, ChangeSet, UUID } from '@/lib/types'

/*
 * What happened in an environment, in words (experience.md, "Health"): what was done, to which
 * services, by whom, and how it went.
 */

export interface Happening {
  id: UUID
  at: string
  /** What was done: "Fix the totals", "Set replicas from 1 to 3", "Put back redis:8". */
  title: string
  /** The title says all there is to say about what it changed. */
  whole?: boolean
  services: string[]
  /** Who did it, when a person did. */
  who?: string
  /** How far it is, while it is under way: "Building". */
  doing?: string
  /** Why nothing came of it: "Cancelled", "Skipped". */
  dropped?: string
  /** What went wrong, in the server's words. */
  problem?: string
  /** Nothing broke: the new version was held back. */
  held?: boolean
  /** What it changed, service by service, and the deployment of each. */
  changes?: Array<ChangeSet['summary'][number] & { deployment?: UUID }>
  /** The deployment it is, when it is only one. */
  deployment?: { id: UUID; serviceId: UUID }
}

/** `names`: the services there are, for a change set that does not say its own. */
export function happening(e: ActivityEntry, names: Map<UUID, string>): Happening | null {
  const { at, changeSet: set, deployment: d } = e
  if (d) {
    return { id: d.id, at, title: deedOf(d), services: [d.service], who: d.author || undefined, ...outcome([d]), deployment: { id: d.id, serviceId: d.serviceId } }
  }
  if (!set) return null
  const of = new Map(set.deployments.map((x) => [x.serviceId, x.id]))
  const nameOf = (id: UUID) => set.summary.find((s) => s.serviceId === id)?.name ?? names.get(id) ?? 'A deleted service'
  const touched = [...new Set([...set.summary.map((s) => s.serviceId), ...of.keys()])]
  const note = set.message.trim()
  const { title, whole } = changed(set.summary)
  const bare = set.summary.every((s) => !s.settings.length && !s.variables.length && !s.shared.length)
  return {
    id: set.id,
    at,
    title: note || title,
    whole: touched.length === 1 && (bare || (!note && whole)),
    services: touched.map(nameOf),
    who: set.author || undefined,
    ...outcome(set.deployments.map((x) => ({ ...x, service: set.deployments.length > 1 ? nameOf(x.serviceId) : undefined }))),
    changes: touched.map((id) => ({
      ...(set.summary.find((s) => s.serviceId === id) ?? { serviceId: id, name: nameOf(id), settings: [], variables: [], shared: [] }),
      deployment: of.get(id),
    })),
  }
}

/** How it went: what went wrong comes first, then what is still under way, then that nothing came of it. */
function outcome(all: Array<{ status: string; statusDetail?: string; service?: string }>): Pick<Happening, 'doing' | 'dropped' | 'problem' | 'held'> {
  const failures = all.filter((d) => d.status === 'failed' || d.status === 'crashed')
  const failed = failures.find((d) => !heldFor(d.statusDetail)) ?? failures[0]
  const held = heldFor(failed?.statusDetail)
  if (held) return { problem: `${all.length > 1 && failed.service ? `${failed.service} was held back` : 'Held back'}: ${held}`, held: true }
  if (failed) {
    const [first] = (failed.statusDetail ?? '').replace(/^deployment failed: /, '').split('\n')
    const why = first.trim() || deploymentStatusInfo(failed.status).label
    return { problem: all.length > 1 && failed.service ? `${failed.service}: ${why}` : upper(why) }
  }
  const busy = all.find((d) => isInProgress(d.status))
  if (busy) return { doing: deploymentStatusInfo(busy.status).label }
  const dropped = all.length > 0 && all.every((d) => d.status === 'cancelled' || d.status === 'skipped')
  return dropped ? { dropped: deploymentStatusInfo(all[0].status).label } : {}
}

const upper = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : s)
/** A label inside a sentence: "Start command" is "start command", "CPU limit" stays. */
const lower = (s: string) => (/^[A-Z][a-z]/.test(s) ? s[0].toLowerCase() + s.slice(1) : s)

/** Things in a row, the first ones by name: "PORT, HOST and 3 more". */
export function listed(all: string[], most = 3): string {
  if (all.length < 2) return all.join('')
  if (all.length <= most) return `${all.slice(0, -1).join(', ')} and ${all.at(-1)}`
  return `${all.slice(0, most - 1).join(', ')} and ${all.length - most + 1} more`
}

const DID = { added: 'Added', edited: 'Changed', removed: 'Deleted' }

/** What was changed, for changes nobody left a note with. */
function changed(summary: ChangeSet['summary']): Pick<Happening, 'title' | 'whole'> {
  const settings = summary.flatMap((s) => s.settings)
  const shared = summary.flatMap((s) => s.shared)
  const variables = [...summary.flatMap((s) => s.variables), ...shared]
  if (settings.length === 1 && variables.length === 0) {
    const [{ path, from, to }] = settings
    const name = lower(settingLabel(path))
    const [was, is] = [settingValue(path, from), settingValue(path, to)]
    if (typeof to === 'boolean') return { title: `Turned ${name} ${is}`, whole: true }
    if (is === null) return { title: `Removed the ${name}` }
    // A command or a list of paths is read in what opens under it.
    if (is.length > SHORT || Array.isArray(to)) return { title: `Changed the ${name}` }
    if (was === null) return { title: `Set ${name} to ${is}`, whole: true }
    return was.length > SHORT ? { title: `Set ${name} to ${is}` } : { title: `Set ${name} from ${was} to ${is}`, whole: true }
  }
  const names = [...new Set([...settings.map((s) => lower(settingLabel(s.path))), ...variables.map((v) => v.key)])]
  if (!names.length) return { title: 'Deployed' }
  const same = settings.length === 0 && new Set(variables.map((v) => v.change)).size === 1
  return { title: `${same ? DID[variables[0].change] : 'Changed'} ${listed(names)}`, whole: same && !shared.length && names.length <= 3 }
}

/** The longest value that is said in a title. */
const SHORT = 32

/** An image as people name it: "postgres:18", without its registry's address and its digest. */
function imageName(ref: string): string {
  const [name] = ref.split('@')
  const parts = name.split('/')
  if (parts.length > 1 && /[.:]|^localhost$/.test(parts[0])) parts.shift()
  return parts.join('/').replace(/^library\//, '')
}

const DEEDS: Record<string, string> = {
  create: 'Created',
  import: 'Imported',
  redeploy: 'Redeployed',
  restore: 'Put back after a failed deployment',
  undelete: 'Put back after it was deleted',
  rebuild: 'Database rebuilt',
  config: 'Settings changed',
  move: 'Moved to another server',
  'move-rollback': 'Moved back to its server',
  failover: 'Took over after its server was lost',
  'standby-follow': 'Followed its database',
  schedule: 'Deployed on schedule',
  'data-import': 'Data imported',
  'password-rotation': 'Password changed',
  'bucket-credentials': 'Bucket credentials changed',
  'bucket-recreated': 'Bucket recreated',
}

/** What a deployment did: the commit it brought, or what else it was for. */
function deedOf(d: NonNullable<ActivityEntry['deployment']>): string {
  const image = d.source.commit ? '' : imageName(d.source.image || d.image || '')
  const commit = d.source.message?.split('\n')[0].trim() || (d.source.commit ? `Commit ${shortSha(d.source.commit)}` : '')
  switch (d.trigger) {
    case 'manual':
    case 'cli':
    case 'push':
      return commit || (image ? `Deployed ${image}` : 'Deployed')
    case 'rollback':
      return commit ? `Put back “${commit}”` : `Put back ${image || 'an earlier deployment'}`
    case 'image-update':
    case 'image-auto-update':
      return `Updated to ${image || 'a newer image'}`
    default:
      return DEEDS[d.trigger] ?? upper(triggerName(d.trigger))
  }
}

import type { ComposeService, SourceConfig } from '@/lib/types'

/** Where a file dropped on a project's map waits for the import page. */
export const COMPOSE_HANDOFF = 'servera.compose'

const DATABASES: Record<string, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
  redis: 'Redis',
  valkey: 'Redis (Valkey)',
  mongo: 'MongoDB',
}

/** The name on its card, also when the project already has a service called so: "db" is then "db-2". */
export function nameOf(s: ComposeService): string {
  if (s.title) return s.title
  if (s.managed && s.database === 'bucket') return 'Bucket'
  const n = /-(\d+)$/.exec(s.slug)?.[1]
  return n && !new RegExp(`[^a-z0-9]${n}$`, 'i').test(s.name) ? s.slug : s.name
}

/** The kind, template and icon a planned service's card shows, and what it runs. */
export function plannedKind(s: ComposeService): { service: { kind: string; template: string; icon: string }; source: SourceConfig } {
  const source = { type: s.build ? 'repo' : s.image ? 'image' : '', image: s.image, autoDeploy: false } as SourceConfig
  if (s.managed && s.database === 'bucket') return { service: { kind: 'bucket', template: 'bucket', icon: 'bucket' }, source }
  if (s.managed) return { service: { kind: 'database', template: s.database ?? '', icon: s.database ?? '' }, source }
  return { service: { kind: 'app', template: '', icon: '' }, source }
}

/** What a planned service becomes: "PostgreSQL 17", "Bucket", or the image it runs. */
export function becomes(s: ComposeService): string {
  if (s.managed && s.database === 'bucket') return 'Bucket'
  if (s.managed && s.database) return [DATABASES[s.database] ?? s.database, s.version].filter(Boolean).join(' ')
  return s.image
}

type Note = NonNullable<ComposeService['notCarried']>[number]

/**
 * Whether what does not come over is missed: a file, a second port. The rest (a container's name, a
 * network) has its answer on Servera.
 */
export const isMissed = (n: Note) =>
  /^(env_file|port \d|file |the Docker socket|privileged|cap_add|devices|secrets and configs|network_mode: host|the image's entrypoint)/.test(n.what) ||
  // A directory of settings, not one that fills by itself.
  (n.what.startsWith('host directory ') && / \/(etc|usr|docker-entrypoint)/.test(n.why))

/** What is missed, by name. */
function missed(s: ComposeService): string[] {
  return (s.notCarried ?? []).filter(isMissed).map((n) => {
    // A file is called what it is called; everything else starts the sentence.
    const file = /^(?:file|host directory) .*?([^/]+)\/?$/.exec(n.what)?.[1]
    return file ?? capital(n.what.replace(/^cap_add: /, ''))
  })
}

/** Starts a sentence; a key of the file stays as it is written there. */
export const capital = (t: string) => (/^\w*_\w*\b/.test(t) ? t : t[0].toUpperCase() + t.slice(1))

/** What its registry said about an image it did not hand over. */
export const missingImage = (s: ComposeService) => s.notCarried?.find((n) => n.what.startsWith('image '))

/** The one line under a planned service's name: what a person has to see to, else what it becomes. */
export function cardLine(s: ComposeService): { text: string; warn?: boolean } {
  if (missingImage(s)) return { text: 'Image not found', warn: true }
  if (s.build) return { text: 'Needs its repository', warn: true }
  const left = missed(s)
  if (left.length === 1) return { text: `${left[0]} ${/^(Devices|Secrets)/.test(left[0]) ? 'stay' : 'stays'} behind`, warn: true }
  if (left.length > 1) return { text: `${left.length} things stay behind`, warn: true }
  return { text: becomes(s) }
}

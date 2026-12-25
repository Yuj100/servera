import type { Lang } from './syntax'
import { megabytes } from './format'
import { written } from './startCommand'

/**
 * Change sets in words (ADR 0056): a setting's path as the Settings tab names it, and its values as
 * a person reads them.
 */

const labels: Record<string, string> = {
  volume: 'Volume',
  'source.type': 'Source',
  'source.repo': 'Repository',
  'source.branch': 'Branch',
  'source.rootDir': 'Root directory',
  'source.watchPaths': 'Watch paths',
  'source.autoDeploy': 'Deploy on push',
  'source.waitForCI': 'Wait for checks',
  'source.image': 'Image',
  'build.builder': 'Builder',
  'build.dockerfilePath': 'Dockerfile path',
  'build.buildCommand': 'Build command',
  'build.staticDir': 'Directory to serve',
  'build.spaFallback': 'Single-page app',
  'build.buildServer': 'Build on a build server',
  'deploy.startCommand': 'Start command',
  'deploy.user': 'User',
  'deploy.workingDir': 'Working directory',
  'deploy.shmSizeMB': 'Shared memory',
  'deploy.preDeployCommand': 'Pre-deploy command',
  'deploy.healthcheckPath': 'Health check path',
  'deploy.healthcheckTimeout': 'Health check timeout',
  'deploy.healthcheckCommand': 'Health check command',
  'deploy.liveness': 'Keep checking',
  'deploy.restartPolicy': 'Restart policy',
  'deploy.maxRestarts': 'Maximum restarts',
  'deploy.replicas': 'Replicas',
  'deploy.cronSchedule': 'Cron schedule',
  'deploy.resources.cpus': 'CPU limit',
  'deploy.resources.memoryMB': 'Memory limit',
  'deploy.drainSeconds': 'Draining',
  'deploy.overlapSeconds': 'Overlap',
  'deploy.pageCheck': 'Check pages before going live',
  'networking.port': 'Port',
  'networking.aliases': 'Private names',
  'source.runtime': 'Runtime',
  'source.runtimeVersion': 'Runtime version',
  'source.mode': 'Runs',
  'source.bundle': 'Code',
  'source.request.url': 'URL',
  'source.request.method': 'Method',
  'source.request.headers': 'Headers',
  'source.request.body': 'Body',
  'source.request.retries': 'Retries',
  'source.request.timeoutSeconds': 'Timeout',
  'deploy.scale.minInstances': 'Scale to zero',
  'deploy.scale.maxInstances': 'At most',
  'deploy.scale.concurrency': 'Requests per instance',
  'deploy.scale.pauseAfterSeconds': 'Pause after',
  'deploy.scale.stopAfterSeconds': 'Stop after',
  'deploy.scale.timeoutSeconds': 'Request timeout',
}

const units: Record<string, string> = {
  'source.request.timeoutSeconds': ' s',
  'deploy.shmSizeMB': ' MB',
  'deploy.healthcheckTimeout': ' s',
  'deploy.drainSeconds': ' s',
  'deploy.overlapSeconds': ' s',
  'deploy.resources.memoryMB': ' MB',
  'deploy.resources.cpus': ' vCPU',
  'deploy.scale.pauseAfterSeconds': ' s',
  'deploy.scale.stopAfterSeconds': ' s',
  'deploy.scale.timeoutSeconds': ' s',
}

/** A setting's name; one Servera does not know yet reads as its path. */
export function settingLabel(path: string): string {
  return labels[path] ?? path
}

// Commands, paths and images: read character by character.
const code = new Set([
  'source.rootDir',
  'source.watchPaths',
  'source.image',
  'source.request.url',
  'source.request.headers',
  'source.request.body',
  'build.dockerfilePath',
  'build.buildCommand',
  'build.staticDir',
  'deploy.startCommand',
  'deploy.workingDir',
  'deploy.preDeployCommand',
  'deploy.healthcheckPath',
  'deploy.healthcheckCommand',
  'deploy.cronSchedule',
])

// What the code is written in, where it is more than a word or a path.
const langs: Record<string, Lang> = {
  'source.request.url': 'value',
  'source.request.headers': 'header-list',
  'source.request.body': 'value',
  'build.buildCommand': 'shell',
  'deploy.startCommand': 'shell',
  'deploy.preDeployCommand': 'shell',
  'deploy.healthcheckCommand': 'shell',
}

/** The language a setting is coloured in, if it has one. */
export const settingLang = (path: string): Lang | undefined => langs[path]

/** Whether a setting's value is written as code. */
export const settingIsCode = (path: string) => code.has(path)

// Switches: the server sends an unset one as null, which for them means off.
const switches = new Set(['source.autoDeploy', 'source.waitForCI', 'build.spaFallback', 'build.buildServer', 'deploy.liveness'])

// Choices, as the Settings tab names them. Where leaving one unset is a choice too, that has a name.
const choices: Record<string, Record<string, string>> = {
  'source.type': { repo: 'Repository', image: 'Image', code: 'Code', http: 'Request' },
  'source.mode': { '': 'On requests', http: 'On requests', worker: 'Always' },
  'build.builder': { '': 'Automatic', railpack: 'Railpack', dockerfile: 'Dockerfile', static: 'Static files' },
  'deploy.restartPolicy': { 'on-failure': 'On failure', always: 'Always', never: 'Never' },
}

/** As much of a request's setting as a list shows. */
const MOST = 300
/** How much of what two long values share stands before what tells them apart: a row may show no more than its first 30 letters. */
const LEAD = 20

/**
 * The body of a request can be a file of its own: a list shows how it begins or, beside `other`, where the
 * two part. Every other setting is shown whole.
 */
export function brief(path: string, value: string, other = ''): string {
  if (!path.startsWith('source.request.') || Math.max(value.length, other.length) <= MOST) return value
  let at = 0
  if (value && other && value !== other) while (value[at] === other[at]) at++
  const from = at < MOST / 2 ? 0 : at - LEAD
  // Half of an emoji at either end is no letter.
  const part = value.slice(from, from + MOST).replace(/^[\uDC00-\uDFFF]|[\uD800-\uDBFF]$/g, '')
  return `${from > 0 ? '…' : ''}${part}${from + MOST < value.length ? '…' : ''}`
}

/** A setting's value in words; null when it is not set. */
export function settingValue(path: string, value: unknown): string | null {
  const said = inWords(path, value)
  return said && brief(path, said)
}

/** What a setting was and what it is, in words that show what changed. */
export function settingValues(path: string, from: unknown, to: unknown): [was: string | null, is: string | null] {
  const [was, is] = [inWords(path, from), inWords(path, to)]
  return [was && brief(path, was, is ?? ''), is && brief(path, is, was ?? '')]
}

function inWords(path: string, value: unknown): string | null {
  if (path === 'deploy.pageCheck') return value === false ? 'off' : 'on' // on when it is not set (ADR 0105)
  const choice = choices[path]?.[typeof value === 'string' ? value : '']
  if (choice) return choice
  if (typeof value === 'number' && units[path] === ' MB') return megabytes(value)
  // Without a number of instances that always run it does not scale at all: that is the switch.
  if (path === 'deploy.scale.minInstances') return typeof value !== 'number' ? 'off' : value === 0 ? 'on' : `${value} always running`
  if (switches.has(path)) return value === true ? 'on' : 'off'
  if (value === null || value === undefined || value === '') return null
  if (typeof value === 'boolean') return value ? 'on' : 'off'
  if (typeof value === 'number') return `${value}${units[path] ?? ''}`
  if (typeof value === 'string') return value
  if (Array.isArray(value)) return (path === 'deploy.startCommand' ? written(value) : value.map(String).join(', ')) || null
  return JSON.stringify(value)
}

// What Servera does with a setting that is left alone, in the words its empty field has.
const leftAlone: Record<string, string> = {
  'source.branch': 'Default branch',
  'source.rootDir': '/',
  'source.request.method': 'GET',
  'source.request.headers': 'None',
  'source.request.body': 'None',
  'source.request.retries': '0',
  'source.request.timeoutSeconds': '30 s',
  'build.builder': 'Automatic',
  'build.dockerfilePath': 'Dockerfile',
  'build.buildCommand': 'Automatic',
  'build.staticDir': 'Automatic',
  'deploy.startCommand': 'Automatic',
  'deploy.user': 'Automatic',
  'deploy.workingDir': 'Automatic',
  'deploy.shmSizeMB': '64 MB',
  'deploy.preDeployCommand': 'None',
  'deploy.healthcheckPath': 'None',
  'deploy.healthcheckCommand': 'None',
  'deploy.restartPolicy': 'On failure',
  'deploy.maxRestarts': '10',
  'deploy.replicas': '1',
  'deploy.cronSchedule': 'None',
  'deploy.resources.cpus': 'No limit',
  'deploy.resources.memoryMB': 'No limit',
  'deploy.drainSeconds': '10 s',
  'networking.port': 'Automatic',
}

/** What a setting without a value comes to: "No limit", "1", or "Not set" where that is all there is to say. */
export const unsetValue = (path: string): string => leftAlone[path] ?? 'Not set'

/** How many changes, counting each setting and variable once. */
export function changeCount(c: { fields: unknown[]; settings: string[]; variables: unknown[]; shared: unknown[] }): number {
  // Sections without field detail (the database's start libraries, point-in-time recovery) count once.
  const extra = c.settings.filter((s) => s === 'database' || s === 'backup').length
  return c.fields.length + extra + c.variables.length + c.shared.length
}

import { capital, cores, duration, megabytes, relativeTime, shortSha } from '@/lib/format'
import type { ServiceTab, SettingsPane } from '@/lib/places'
import { deploymentStatusInfo, heldFor, isInProgress } from '@/lib/status'
import { triggerName } from '@/lib/triggers'
import type { Deployment, DeploymentLogLine, ServiceConfig } from '@/lib/types'
import { serviceWords, type Word } from '@/lib/words'

/*
 * What a deployment says about itself (experience.md, "Ship" and "Fix"): what was deployed and by whom,
 * how far it is, why it failed and where that is mended. The list and the page say it with these words.
 */

// ---- what and who -------------------------------------------------------------------------------

/** An image as people name it: "postgres:16", "acme/api:2.14.0", without the registry and the digest. */
export function imageName(ref: string): string {
  const [name, digest] = ref.split('@')
  const parts = name.split('/')
  if (parts.length > 1 && /[.:]|^localhost$/.test(parts[0])) parts.shift()
  const short = parts.join('/')
  return digest && !/:[^/]*$/.test(short) ? `${short}@${digest.replace(/^sha256:/, '').slice(0, 12)}` : short
}

/** Where an image comes from: "ghcr.io", or Docker Hub when it names no registry. */
const registryOf = (ref: string) => /^([^/]*[.:][^/]*|localhost)\//.exec(ref)?.[1].replace(/^(?:index\.)?docker\.io$/, 'Docker Hub') ?? 'Docker Hub'

/** The image a deployment runs, in full, or '' when it was built. */
export function imageOf(d: Deployment): string {
  return d.source.commit || d.config.source.type !== 'image' ? '' : d.source.image || d.config.source.image || d.image
}

/** Every version of a function was called this once. */
const UNNAMED = 'Function code'

/**
 * What was deployed: the note of the changes it brought, else the commit's subject, else the image. One
 * without any of these is told by who deployed it.
 */
export function titleOf(d: Deployment, person: string | undefined): string {
  const subject = d.source.message?.split('\n')[0].trim()
  const image = imageOf(d)
  return d.changeMessage || (subject !== UNNAMED && subject) || (d.source.commit ? `Commit ${shortSha(d.source.commit)}` : image ? imageName(image) : whoOf(d, person))
}

const did: Record<string, string> = {
  manual: 'Deployed',
  cli: 'Deployed',
  push: 'Pushed',
  create: 'Created',
  import: 'Imported',
  redeploy: 'Redeployed',
  rollback: 'Put back',
  undelete: 'Put back',
  config: 'Changed',
  move: 'Moved',
  'move-rollback': 'Moved back',
  'image-update': 'Updated',
}

/** These say more without a person than their verb alone does. */
const ofItself = new Set(['config', 'move', 'move-rollback', 'image-update'])

/** "Pushed by Ada Lovelace", or what started it when nobody did. `person` is who asked for it, if known. */
export function whoOf(d: Deployment, person: string | undefined): string {
  const name = d.trigger === 'push' ? d.source.authorName : person
  const verb = did[d.trigger]
  if (name && verb) return `${verb} by ${name}`
  return verb && !ofItself.has(d.trigger) ? verb : capital(triggerName(d.trigger))
}

// ---- why it failed ------------------------------------------------------------------------------

/** Where a failure is mended. */
export type Fix =
  | { label: string; tab: ServiceTab; section?: string }
  | { label: string; pane: SettingsPane }
  | { label: string; servers: true }
  | { label: string; latest: true }
  | { label: string; checks: true }

export interface Problem {
  /** What happened, as a heading: "It ran out of memory". */
  title: string
  /** What else is known, a sentence. */
  detail?: string
  /** The app's own words that say why. */
  line?: string
  fix?: Fix
  /** Nothing broke for anybody: the new version was not switched to (ADR 0105). */
  held?: boolean
}

const settings = (label: string, section: string): Fix => ({ label, tab: 'settings', section })
const BUILD = settings('Build Settings', 'build')
const SOURCE = settings('Source Settings', 'source')
const DEPLOY = settings('Deploy Settings', 'deploy')
const MEMORY = settings('Raise Memory', 'scale')
const VARIABLES: Fix = { label: 'Edit Variables', tab: 'variables' }
const ACCESS: Fix = { label: 'Give Access', pane: 'sources' }

/** What the app printed last often names what it misses: a variable, or the program it was told to start. */
function fixOfLine(line: string | undefined): Fix | undefined {
  if (!line) return undefined
  if (/environment variable|\benv(ironment)? var|\bKeyError\b/i.test(line)) return VARIABLES
  if (/\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b/.test(line) && /missing|required|not set|undefined|must be|empty|invalid/i.test(line)) return VARIABLES
  if (/ECONNREFUSED|ENOTFOUND|connection refused|no such host|authentication failed|access denied for user/i.test(line)) return VARIABLES
  if (/cannot find module|no such file|command not found|executable file not found|no module named|modulenotfound/i.test(line)) return DEPLOY
  return undefined
}

const exit = (code: string) => `Exit code ${code}.`
const listed = (names: string[]) => (names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`)
/** The server's own words as a sentence. */
const sentence = (s: string) => {
  const t = capital(s.trim())
  return !t || /[.!?…]$/.test(t) ? t : `${t}.`
}

type Rule = [RegExp, (m: RegExpExecArray) => Problem]

/** The sentences a deployment ends with (internal/server/deployer.go, internal/agent), and what each means to a person. */
const rules: Rule[] = [
  [/^build failed: .*process "(?:\/bin\/(?:ba)?sh (?:-o pipefail )?-c )?([\s\S]+?)" did not complete successfully: exit code: (\d+)/, ([, run, code]) => ({ title: 'The build failed', detail: code === '137' ? `“${run}” was killed, usually for lack of memory.` : `“${run}” ended with exit code ${code}.`, fix: BUILD })],
  [/^build failed: (?:failed to solve: )?([\s\S]*)$/, ([, why]) => ({ title: 'The build failed', detail: sentence(why), fix: BUILD })],
  [/^railpack could not determine/, () => ({ title: 'Servera cannot tell how to build this app', detail: 'Add a Dockerfile to it, or set its build and start commands.', fix: BUILD })],
  [/^railpack: ([\s\S]*)$/, ([, why]) => ({ title: 'The build could not be planned', detail: sentence(why), fix: BUILD })],
  [/^root directory "(.+)" does not exist/, ([, dir]) => ({ title: `There is no folder ${dir} in the repository`, fix: SOURCE })],
  [/^dockerfile "(.+)" not found/, ([, file]) => ({ title: `There is no ${file} in the repository`, fix: BUILD })],
  [/^the directory to serve, "(.+)", does not exist/, ([, dir]) => ({ title: `There is no folder ${dir} to serve`, fix: BUILD })],
  [/^cannot access (\S+?): /, ([, repo]) => ({ title: 'The repository cannot be read', detail: `${repo.replace(/^https?:\/\/(github\.com\/)?/, '').replace(/\.git$/, '')} is private or does not exist.`, fix: ACCESS })],
  [/^branch, tag or commit "(.+)" not found/, ([, ref]) => ({ title: `There is no branch, tag or commit ${ref}`, fix: SOURCE })],
  [/^(.+) is now at (\S+), not the commit (\S+?) this deployment builds/, ([, branch, head]) => ({ title: `${branch} has moved on`, detail: `Its newest commit is ${head}.`, fix: { label: 'Deploy Latest Commit', latest: true } })],
  [/^cannot build \S+: ([\s\S]*)$/, ([, why]) => ({ title: 'The repository cannot be built', detail: sentence(why), fix: ACCESS })],
  [/^pull image: (\S+) is private or does not exist/, ([, ref]) => ({ title: 'The image cannot be pulled', detail: `${ref} is private or does not exist.`, fix: SOURCE })],
  [/^pull image: the registry refused the saved credentials(?: for (\S+?))?[:.]?(?:\s|$)/, ([, host]) => ({ title: `${host || 'The registry'} refused the saved password`, fix: { label: 'Sources', pane: 'sources' } })],
  [/^pull image: (\S+) has no build for this server's processor/, ([, ref]) => ({ title: "The image does not run on this server's processor", detail: `${ref} has no build for it.`, fix: SOURCE })],
  [/^pull image: (?:there is no image|pull) (\S+?):? [\s\S]*(?:: not found|manifest unknown)/, ([, ref]) => ({ title: 'The image cannot be pulled', detail: `There is no ${imageName(ref)}.`, fix: SOURCE })],
  [/^pull image: pull (\S+): [\s\S]*(?:toomanyrequests|too many requests|rate limit)/i, ([, ref]) => ({ title: `${registryOf(ref)} lets no more be pulled for now`, detail: 'Wait a while, or give it an account.', fix: { label: 'Sources', pane: 'sources' } })],
  [/^pull image: (.+?) limits how often images can be pulled/, ([, host]) => ({ title: `${host} lets no more be pulled for now`, detail: 'Wait a while, or give it an account.', fix: { label: 'Sources', pane: 'sources' } })],
  [/^pull image: (?:pull \S+: )?(?:Error response from daemon: )?([\s\S]*)$/, ([, why]) => ({ title: 'The image cannot be pulled', detail: sentence(why) })],
  [/^pre-deploy command exited with code (\d+)(?:; it last printed: ([\s\S]+))?/, ([, code, line]) => ({ title: 'The pre-deploy command failed', detail: line ? undefined : exit(code), line, fix: fixOfLine(line) ?? DEPLOY })],
  [/^resolve variables: ([\s\S]*)$/, ([, why]) => ({ title: 'A variable cannot be resolved', detail: sentence(why), fix: VARIABLES })],
  [/^the service has no source/, () => ({ title: 'There is nothing to deploy yet', detail: 'Connect a repository or an image.', fix: SOURCE })],
  [/^the function has no files yet/, () => ({ title: 'The function has no code yet', fix: { label: 'Write It', tab: 'code' } })],
  [/^preparing the function failed \(exit code (\d+)\)(?:; it last printed: ([\s\S]+))?/, ([, code, line]) => ({ title: 'The function could not be prepared', detail: line ? undefined : exit(code), line, fix: { label: 'Edit Code', tab: 'code' } })],
  [/^this server's agent is older than ([^:]+)/, () => ({ title: 'Its server needs an update first', fix: { label: 'Updates', pane: 'updates' } })],
  [/^the previous deployment did not stop within 2 minutes/, () => ({ title: 'The previous deployment did not stop', detail: 'Its volume can only be used by one at a time.' })],
  [/^server offline: ([\s\S]*)$/, ([, why]) => ({ title: 'No server could take it', detail: sentence(why), fix: { label: 'Servers', servers: true } })],
  [/^(?:deployment failed: )?(?:container was killed: )?out of memory/, () => ({ title: 'It ran out of memory', fix: MEMORY })],
  [/^deployment failed: container exited with code (\d+)(?:; it last printed: ([\s\S]+))?/, ([, code, line]) => ({ title: 'It stopped while starting', detail: line ? undefined : exit(code), line, fix: fixOfLine(line) ?? (code === '127' ? DEPLOY : undefined) })],
  [/^deployment failed: the container crashed (\d+) times while starting(?:; (?:it last printed: ([\s\S]+)|check the deploy logs))?/, ([, n, line]) => ({ title: 'It keeps stopping while it starts', detail: line ? undefined : `${n} times in a row.`, line, fix: fixOfLine(line) })],
  [/^deployment failed: not healthy before timeout: health check (\S+) returned (\d+)/, ([, path, code]) => ({ title: 'It never passed its health check', detail: `${path} answered ${code}.`, fix: settings('Change Health Check', 'deploy') })],
  [/^deployment failed: not healthy before timeout: health check (\S+?):? ([\s\S]*)$/, ([, path, why]) => ({ title: `Nothing answered at ${path}`, detail: /refused/.test(why) ? 'Nothing listens on its port.' : /timeout|deadline/i.test(why) ? 'It took too long.' : sentence(why), fix: /refused/.test(why) ? settings('Change Port', 'networking') : settings('Change Health Check', 'deploy') })],
  [/^deployment failed: not healthy before timeout: port (\d+) is not accepting/, ([, port]) => ({ title: `Nothing answers on port ${port}`, fix: settings('Change Port', 'networking') })],
  [/^deployment failed: not healthy before timeout: health command exited with code (\d+)(?:: ([\s\S]+))?/, ([, code, line]) => ({ title: 'It never passed its health check', detail: line ? undefined : exit(code), line, fix: settings('Change Health Check', 'deploy') })],
  [/^deployment failed: not healthy before timeout: ([\s\S]*)$/, ([, why]) => ({ title: 'It was not ready in time', detail: sentence(why), fix: settings('Change Health Check', 'deploy') })],
  [/^deployment did not become healthy in time/, () => ({ title: 'It was not ready in time', fix: settings('Change Health Check', 'deploy') })],
  [/^exited with code (\d+)/, ([, code]) => ({ title: 'It stopped by itself', detail: exit(code) })],
  [/^not responding to its health check/, () => ({ title: 'It stopped answering its health check' })],
  [/^CI failed(?:: ([\s\S]+))?$/, ([, checks]) => ({ title: 'Its checks failed', detail: checks && `${capital(listed(checks.replace(/ \([\w ]+\)/g, '').split(', ')))} did not pass.`, fix: { label: 'View Checks', checks: true } })],
  [/^CI did not finish within (.+)$/, ([, time]) => ({ title: 'Its checks did not finish', detail: `They had ${time}.`, fix: { label: 'View Checks', checks: true } })],
  [/^Servera cannot read this commit's checks:? ?([\s\S]*)$/, ([, why]) => ({ title: 'Its checks cannot be read', detail: sentence(why), fix: ACCESS })],
]

/** The line that names an error, among what the app printed while a page was opened. */
export const telling = (lines: string[] = []): string | undefined =>
  (lines.find((l) => /^(?:Uncaught )?[\w$.:]*(?:Error|Exception): ./.test(l)) ?? lines.find((l) => /error|exception|panic|fatal/i.test(l)))?.trim()

/** Why a deployment did not make it, or stopped: null when nothing is wrong with it. */
export function problemOf(d: Deployment): Problem | null {
  const detail = d.statusDetail
  const held = heldFor(detail)
  if (held) return { title: 'Held back', detail: sentence(held), line: telling(d.check?.pages.find((p) => p.broken)?.lines), held: true }
  const checks = d.status === 'skipped' && /^(CI |Servera cannot read)/.test(detail)
  if (d.status !== 'failed' && d.status !== 'crashed' && !checks) return null
  for (const [re, say] of rules) {
    const m = re.exec(detail)
    if (m) return inItsPlace(say(m), d.config)
  }
  const file = /^(\S+\.(?:json|toml|ya?ml)): ([\s\S]+)$/.exec(detail)
  if (file) return { title: `${file[1]} has a mistake`, detail: sentence(file[2]) }
  const why = detail.replace(/^deployment failed: /, '')
  return { title: d.status === 'crashed' ? 'It stopped by itself' : 'The deployment failed', detail: why ? sentence(why) : undefined }
}

/** A function is mended in its code, and an image has no build. */
function inItsPlace(p: Problem, config: ServiceConfig): Problem {
  if (!p.fix || !('section' in p.fix) || p.fix.section !== 'build' || config.source.type === 'repo') return p
  return { ...p, fix: config.source.type === 'code' ? { label: 'Edit Code', tab: 'code' } : undefined }
}

/** The same in one line, for a row: what the app said itself, else what is known. */
export function reasonOf(d: Deployment): string | null {
  const p = problemOf(d)
  // Of one that was held back the page says more than the app: that it is not live comes first.
  return p && ((!p.held && p.line) || (p.detail ? `${p.title}. ${p.detail}` : p.title))
}

/**
 * Whether it was held back and can still go live as it is: nothing newer is live or on its way
 * (NewerDeployment in internal/server/store.go).
 */
export const canGoAnyway = (d: Deployment, all: Deployment[]): boolean =>
  !!heldFor(d.statusDetail) && !all.some((x) => Date.parse(x.createdAt) > Date.parse(d.createdAt) && (x.status === 'active' || x.status === 'crashed' || (x.status !== 'waiting' && isInProgress(x.status))))

/**
 * The secrets a person can say are meant to be public, when they are all it was held back for. Three of
 * them at once are a mistake, not a choice, and the source code (.git) is no variable.
 */
export function meantPublic({ check }: Deployment): string[] {
  const names = [...new Set((check?.leaks ?? []).filter((l) => !l.before).map((l) => l.name))]
  return names.length > 2 || names.includes('.git') || check?.pages.some((p) => p.broken) ? [] : names
}

/** The secrets everybody can read of the version that serves, but for those meant to be public. */
export const shownSecrets = ({ status, check }: Deployment, isPublic: string[] = []) => (status === 'active' ? (check?.leaks ?? []) : []).filter((l) => !isPublic.includes(l.name))

/** Stopped by a person, and nothing took its place. */
export const wasStopped = (d: Deployment) => d.status === 'removed' && d.statusDetail === 'stopped by user'

/** Its word: "Live", "Building", "Failed"; "Stopped" when a person stopped the service. */
export const wordOf = (d: Deployment): Word => (wasStopped(d) ? serviceWords.stopped : deploymentStatusInfo(d.status))

/** What else its word leaves open: "Cancelled for a newer one", "Removed, live for 20 hr", or when it crashed. */
export function asideOf(d: Deployment, now = Date.now()): string {
  const why = d.statusDetail
  if (d.status === 'crashed') return relativeTime(d.updatedAt, now)
  if (d.status === 'cancelled') return /superseded/i.test(why) ? 'for a newer one' : ''
  if (d.status === 'skipped') return /newer commit/i.test(why) ? 'for a newer commit' : ''
  if (d.status !== 'removed') return ''
  if (why.startsWith('moving to ')) return `to move to ${why.slice(10)}`
  if (why && !wasStopped(d) && !why.startsWith('replaced by a newer')) return why
  return d.liveAt ? `live for ${duration(Date.parse(d.updatedAt) - Date.parse(d.liveAt))}` : ''
}

/** What it waits for, or how much of the data is there: "Unit tests and lint", "Copying the data to hel1-b: 72 MB of 118 MB". */
export const waitsFor = (d: Deployment) => capital(d.statusDetail.replace(/^Waiting for (.*)$/, (_, names: string) => (names === 'CI' ? '' : listed(names.split(', ')))))

// ---- how far it is ------------------------------------------------------------------------------

/** What its clock counts from: the build's start, as on the map, or the wait before it. */
export const runningSince = (d: Deployment) => Date.parse(d.buildStartedAt ?? d.createdAt)

export interface Step {
  id: 'move' | 'build' | 'prepare' | 'start' | 'check' | 'live'
  label: string
  state: 'done' | 'now' | 'later' | 'failed' | 'held' | 'stopped'
  /** How long it took, in ms, once it is over. */
  took?: number
  /** Its first line in the log. */
  seq?: number
}

const time = (iso: string | null | undefined) => (iso ? Date.parse(iso) : undefined)

/**
 * The steps of a deployment and how long each took. The server records when it was built, started and
 * live; what lies between (the command before it starts, the check) is where the log says it began. While
 * it is under way the steps to come are there too; once it is over, only those it took.
 */
export function stepsOf(d: Deployment, lines: DeploymentLogLine[]): Step[] {
  const busy = isInProgress(d.status)
  const began = time(d.buildStartedAt)
  const started = time(d.startedAt)
  const live = time(d.liveAt)
  const over = busy ? undefined : (live ?? time(d.finishedAt) ?? time(d.updatedAt))
  const at = (l: DeploymentLogLine | undefined) => (l ? Date.parse(l.ts) : undefined)
  const first = (from: number | undefined, test: (l: DeploymentLogLine) => boolean) => (from === undefined ? undefined : lines.find((l) => Date.parse(l.ts) >= from && test(l)))

  // The build ends at the deploy's first words; the lines a deployment ends with are not among them.
  const next = first(began, (l) => l.stream === 'deploy' && !/^(✖|Cancelled|Superseded)/.test(l.line))
  const prepare = first(began, (l) => l.line.startsWith('Running pre-deploy command'))
  const check = first(started, (l) => l.line.startsWith('Checking '))
  const start = prepare ? first(at(prepare), (l) => l.stream === 'deploy' && l.line.startsWith('Starting ')) : next
  const built = at(next) ?? (started !== undefined || live !== undefined ? time(d.buildFinishedAt) : undefined)

  const job = !!d.config.deploy.cronSchedule
  const image = d.config.source.type === 'image'
  const steps: Array<Omit<Step, 'state' | 'took'> & { from?: number; to?: number }> = [
    ...(d.trigger === 'move' && d.status === 'moving' ? [{ id: 'move' as const, label: 'Move', from: time(d.createdAt) }] : []),
    { id: 'build', label: image ? 'Pull' : 'Build', from: began, to: built, seq: lines[0]?.seq },
    ...(d.config.deploy.preDeployCommand && !(over !== undefined && !prepare) ? [{ id: 'prepare' as const, label: 'Pre-Deploy', from: at(prepare), to: at(start) ?? started, seq: prepare?.seq }] : []),
    ...(job
      ? []
      : [
          { id: 'start' as const, label: 'Start', from: prepare ? (at(start) ?? started) : built, to: at(check) ?? live, seq: start?.seq },
          { id: 'check' as const, label: 'Check', from: at(check), to: live, seq: check?.seq },
        ]),
  ]
  // The step it is in, or where it ended: the last one that began.
  const reached = steps.filter((s) => s.from !== undefined)
  const last = reached[reached.length - 1]
  if (!busy) {
    const end = heldFor(d.statusDetail) ? 'held' : d.status === 'failed' ? 'failed' : d.status === 'cancelled' ? 'stopped' : 'done'
    return reached.map(({ from, to, ...s }) => ({ ...s, state: s.id === last.id && live === undefined ? end : 'done', took: Math.max(0, (to ?? over ?? from!) - from!) }))
  }
  return [
    ...steps.map(({ from, to, ...s }): Step => {
      if (from === undefined) return { ...s, state: 'later' }
      if (s.id === last?.id) return { ...s, state: 'now' }
      return { ...s, state: 'done', took: Math.max(0, (to ?? from) - from) }
    }),
    { id: 'live', label: 'Live', state: 'later' },
  ]
}

/** How far around the ring is: for one that ended before it was live, where it stopped. */
export function reachOf(steps: Step[]): number {
  const last = steps[steps.length - 1]?.id
  return last === 'check' ? 0.8 : last === 'start' ? 0.6 : last === 'prepare' ? 0.5 : last === 'build' ? 0.35 : 0.12
}

// ---- its settings -------------------------------------------------------------------------------

/** Whether it ran with the settings the service has now, so that putting it back and redeploying it are the same. */
export function sameSettings(d: Deployment, now: ServiceConfig): boolean {
  const rest = ({ source: _source, ...c }: ServiceConfig) => JSON.stringify(c)
  return rest(d.config) === rest(now)
}

/** Whether it served once: only such a one can be put back. */
export const wasLive = (d: Deployment) => !!d.liveAt || (d.status === 'removed' && !!d.startedAt)

const builders: Record<string, string> = { railpack: 'Railpack', dockerfile: 'Dockerfile', static: 'Static files' }
const restarts: Record<string, string> = { always: 'Always', never: 'Never' }
/** What it means that a setting was left alone, where that has a word. */
const alone: Record<string, string> = { Replicas: '1', Restart: 'on failure', Builder: 'automatic' }

export interface Setting {
  name: string
  value: string
  /** What it is today, when that is something else. */
  now?: string
}

/** The settings a deployment ran with that were not left to Servera, or are not today. */
export function settingsOf(then: ServiceConfig, now: ServiceConfig): Setting[] {
  const today = named(now)
  return Object.entries(named(then)).flatMap(([name, value]) => {
    const other = today[name]
    if (value === other) return value ? [{ name, value }] : []
    const unset = alone[name] ?? 'not set'
    return [{ name, value: value || capital(unset), now: other || unset }]
  })
}

function named({ source, build, deploy, networking }: ServiceConfig): Record<string, string> {
  const all: Record<string, string | number | undefined | null> = {
    Image: source.type === 'image' ? source.image : '',
    Branch: source.type === 'repo' ? source.branch : '',
    'Root directory': source.rootDir,
    'Watch paths': source.watchPaths?.join(', '),
    Runtime: [source.runtime, source.runtimeVersion].filter(Boolean).join(' '),
    Builder: builders[build.builder ?? ''],
    Dockerfile: build.dockerfilePath,
    'Folder served': build.staticDir,
    'Build command': build.buildCommand,
    'Pre-deploy command': deploy.preDeployCommand,
    'Start command': deploy.startCommand,
    Port: networking.port,
    'Health check': deploy.healthcheckPath || deploy.healthcheckCommand,
    'Health check timeout': deploy.healthcheckTimeout && `${deploy.healthcheckTimeout} s`,
    Schedule: deploy.cronSchedule,
    Replicas: deploy.replicas && deploy.replicas > 1 ? deploy.replicas : '',
    CPU: deploy.resources.cpus && cores(deploy.resources.cpus),
    Memory: deploy.resources.memoryMB && megabytes(deploy.resources.memoryMB),
    Restart: restarts[deploy.restartPolicy ?? ''],
    'Restarts at most': deploy.maxRestarts,
    User: deploy.user,
    'Working directory': deploy.workingDir,
  }
  return Object.fromEntries(Object.entries(all).map(([name, value]) => [name, value ? String(value) : '']))
}

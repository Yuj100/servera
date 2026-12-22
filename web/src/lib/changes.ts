/**
 * Change sets in words (ADR 0056): a setting's path as the Settings tab names it, and its values as
 * a person reads them.
 */

const labels: Record<string, string> = {
  'source.type': 'Source',
  'source.repo': 'Repository',
  'source.branch': 'Branch',
  'source.rootDir': 'Root directory',
  'source.watchPaths': 'Watch paths',
  'source.autoDeploy': 'Deploy on push',
  'source.waitForCI': 'Wait for CI',
  'source.image': 'Image',
  'build.builder': 'Builder',
  'build.dockerfilePath': 'Dockerfile path',
  'build.buildCommand': 'Build command',
  'build.staticDir': 'Static directory',
  'build.spaFallback': 'Single-page app fallback',
  'deploy.startCommand': 'Start command',
  'deploy.user': 'User',
  'deploy.workingDir': 'Working directory',
  'deploy.shmSizeMB': 'Shared memory',
  'deploy.preDeployCommand': 'Pre-deploy command',
  'deploy.healthcheckPath': 'Healthcheck path',
  'deploy.healthcheckTimeout': 'Healthcheck timeout',
  'deploy.healthcheckCommand': 'Healthcheck command',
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
}

const units: Record<string, string> = {
  'deploy.shmSizeMB': ' MB',
  'deploy.healthcheckTimeout': 's',
  'deploy.drainSeconds': 's',
  'deploy.overlapSeconds': 's',
  'deploy.resources.memoryMB': ' MB',
  'deploy.resources.cpus': ' vCPU',
}

/** A setting's name; one Servera does not know yet reads as its path. */
export function settingLabel(path: string): string {
  return labels[path] ?? path
}

// Switches: the server sends an unset one as null, which for them means off.
const switches = new Set(['source.autoDeploy', 'source.waitForCI', 'build.spaFallback', 'deploy.liveness'])

/** A setting's value in words; null when it is not set. */
export function settingValue(path: string, value: unknown): string | null {
  if (path === 'deploy.pageCheck') return value === false ? 'off' : 'on' // on when it is not set (ADR 0105)
  if (switches.has(path)) return value === true ? 'on' : 'off'
  if (value === null || value === undefined || value === '') return null
  if (typeof value === 'boolean') return value ? 'on' : 'off'
  if (typeof value === 'number') return `${value}${units[path] ?? ''}`
  if (typeof value === 'string') return value
  if (Array.isArray(value)) return value.map(String).join(', ')
  return JSON.stringify(value)
}

/** How many changes, counting each setting and variable once. */
export function changeCount(c: { fields: unknown[]; settings: string[]; variables: unknown[]; shared: unknown[] }): number {
  // Sections without field detail (the database's start libraries, point-in-time recovery) count once.
  const extra = c.settings.filter((s) => s === 'database' || s === 'backup').length
  return c.fields.length + extra + c.variables.length + c.shared.length
}

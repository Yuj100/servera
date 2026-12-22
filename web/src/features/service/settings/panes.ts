import type { Place } from '@/lib/places'

const titles = {
  general: 'General',
  source: 'Source',
  database: 'Database',
  networking: 'Networking',
  // Not Deploy: that is what the button beside it does.
  deploy: 'Running',
  scale: 'Scale',
  alerts: 'Alerts',
}
export type SettingPane = keyof typeof titles

const has: Record<string, SettingPane[]> = {
  app: ['general', 'source', 'networking', 'deploy', 'scale', 'alerts'],
  // How Servera starts and restarts a database is in the pane of the database itself.
  database: ['general', 'database', 'networking', 'scale', 'alerts'],
}

/** The panes of a service's settings, by what it is: only those that mean something for it. */
export const settingPanes = (kind: string): Place<SettingPane>[] => (has[kind] ?? has.app).map((id) => ({ id, label: titles[id] }))

/** What the sections were called while Settings was one long page: links to them keep working. */
function paneOf(kind: string, section?: string): [SettingPane | undefined, string?] {
  if (section === 'danger') return ['general', 'delete']
  if (kind === 'database' && (section === 'source' || section === 'build' || section === 'deploy')) return ['database']
  if (section === 'storage') return ['scale', 'volume']
  if (section === 'build') return ['source', 'build.builder']
  return [settingPanes(kind).find((p) => p.id === section)?.id]
}

/** Settings that are changed together, in a dialog behind one row. */
const together: Record<string, string> = {
  'deploy.healthcheckCommand': 'deploy.healthcheckPath',
  'deploy.healthcheckTimeout': 'deploy.healthcheckPath',
  'deploy.liveness': 'deploy.healthcheckPath',
  'deploy.scale.minInstances': 'deploy.scale',
  'deploy.scale.concurrency': 'deploy.scale.maxInstances',
  'deploy.scale.timeoutSeconds': 'deploy.scale.maxInstances',
  'deploy.scale.pauseAfterSeconds': 'deploy.scale.maxInstances',
  'deploy.scale.stopAfterSeconds': 'deploy.scale.maxInstances',
}

/**
 * Where an address leads (?section=networking&target=api.example.com): the pane, and the row in it to
 * light once. A setting's row has its path ("deploy.drainSeconds"), a domain's its hostname.
 */
export function settingPlace(kind: string, section?: string, target?: string): { pane: SettingPane; row?: string } {
  const [pane, row] = paneOf(kind, section)
  return pane ? { pane, row: target ? (together[target] ?? target) : row } : { pane: 'general' }
}

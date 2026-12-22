import type { Place } from '@/lib/places'

const titles = {
  source: 'Source',
  networking: 'Networking',
  // Not Deploy: that is what the button beside it does.
  deploy: 'Running',
  scale: 'Scale',
  alerts: 'Alerts',
}
export type SettingPane = keyof typeof titles
/** Where an address leads: a part, or the page itself. */
type Pane = SettingPane | 'top'

/** The parts of an app's settings, in their order down the page. A database's page has its own. */
export const settingPanes = (kind: string): Place<SettingPane>[] => (kind === 'database' ? [] : (Object.keys(titles) as SettingPane[]).map((id) => ({ id, label: titles[id] })))

/** Where on its page a database has what is a part of its own for an app. */
const inDatabase: Record<string, string> = { database: 'version', networking: 'public', scale: 'server', storage: 'volume', alerts: 'alerts' }

/** What the parts were called before: links to them keep working. */
function paneOf(kind: string, section?: string): [Pane | undefined, string?] {
  if (section === 'danger') return ['top', 'delete']
  if (kind === 'database') return ['top', section && inDatabase[section]]
  if (section === 'storage') return ['scale', 'volume']
  if (section === 'build') return ['source', 'build.builder']
  if (section === 'general') return ['top']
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
 * Where an address leads (?section=networking&target=api.example.com): the part, and the row in it to
 * light once. A setting's row has its path ("deploy.drainSeconds"), a domain's its hostname.
 */
export function settingPlace(kind: string, section?: string, target?: string): { pane: Pane; row?: string } {
  const [pane, row] = paneOf(kind, section)
  return pane ? { pane, row: target ? (together[target] ?? target) : row } : { pane: 'top' }
}

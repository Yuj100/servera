// The places of the dashboard (docs/design/experience.md, "The places"), and where the addresses of
// earlier versions lead: links in old notifications, bookmarks and guides keep working.

export const SETTINGS_PANES = ['you', 'notifications', 'backups', 'domains', 'sources', 'extensions', 'people', 'updates', 'agents', 'administrators', 'sign-in', 'activity'] as const
export type SettingsPane = (typeof SETTINGS_PANES)[number]

/** What a pane is called: in the list, as a page's title, in the browser's tab. */
export const SETTINGS_NAMES: Record<SettingsPane, string> = {
  you: 'You',
  notifications: 'Notifications',
  backups: 'Backups',
  domains: 'Domains',
  sources: 'Sources',
  extensions: 'Extensions',
  people: 'People',
  updates: 'Updates',
  agents: 'Agents and Tokens',
  administrators: 'Administrators',
  'sign-in': 'Sign-In',
  activity: 'Activity Log',
}

/** The pane an address names, by today's name or by the anchor it had when Settings was one page. */
export function settingsPane(name: string | undefined): SettingsPane {
  const old: Record<string, SettingsPane> = {
    account: 'you',
    audit: 'activity',
    cloudflare: 'domains',
    github: 'sources',
    members: 'people',
    registries: 'sources',
    signin: 'sign-in',
    tokens: 'agents',
    workspace: 'people',
  }
  if (SETTINGS_PANES.includes(name as SettingsPane)) return name as SettingsPane
  return old[name ?? ''] ?? 'you'
}

export const PROJECT_PANES = ['general', 'variables'] as const
export type ProjectPane = (typeof PROJECT_PANES)[number]

export const PROJECT_PANE_NAMES: Record<ProjectPane, string> = {
  general: 'General',
  variables: 'Variables',
}

export const projectPane = (name: string | undefined): ProjectPane => (name === 'variables' ? name : 'general')

/** The groups of General that something leads to: the hash of an address, and the group's id on the page. */
export type ProjectGroup = 'environments' | 'tokens' | 'webhooks'

/** The group an address names; each was a pane of its own once. */
export function projectGroup(name: string | undefined): ProjectGroup | undefined {
  const groups: Record<string, ProjectGroup> = { environments: 'environments', previews: 'environments', access: 'tokens', tokens: 'tokens', webhooks: 'webhooks' }
  return groups[name ?? '']
}

/** A place in the bar: its word, and where it is. */
export interface Place<T extends string> {
  id: T
  label: string
}

export const SERVICE_TABS = ['overview', 'code', 'data', 'deployments', 'backups', 'logs', 'variables', 'settings'] as const
export type ServiceTab = (typeof SERVICE_TABS)[number]

export function serviceTab(name: unknown): ServiceTab | undefined {
  const old: Record<string, ServiceTab> = { bucket: 'overview', database: 'data', files: 'overview', metrics: 'overview', terminal: 'overview' }
  if (typeof name !== 'string') return undefined
  return SERVICE_TABS.includes(name as ServiceTab) ? (name as ServiceTab) : old[name]
}

const place = (id: ServiceTab, label: string): Place<ServiceTab> => ({ id, label })

/**
 * The places of a service, by what it is: the first one always answers "is it all right?". Whoever only
 * looks (`reads` is false) has none where there is nothing but secrets, or the rows of a database.
 */
export function servicePlaces(service: { kind: string; standbyOf?: string | null }, isFunction: boolean, reads = true): Place<ServiceTab>[] {
  const overview = place('overview', 'Overview')
  const settings = place('settings', 'Settings')
  if (service.kind === 'bucket') return [overview, settings]
  if (service.kind === 'database') {
    return [
      overview,
      ...(reads ? [place('data', 'Data')] : []),
      // A standby's backups are its database's (ADR 0032).
      ...(service.standbyOf ? [] : [place('backups', 'Backups')]),
      place('logs', 'Logs'),
      settings,
    ]
  }
  return [
    overview,
    // A function's files (ADR 0067), next to whether it runs.
    ...(isFunction ? [place('code', 'Code')] : []),
    place('deployments', 'Deployments'),
    place('logs', 'Logs'),
    ...(reads ? [place('variables', 'Variables')] : []),
    settings,
  ]
}

/** The places of a volume. A database's is backed up, moved and deleted as the database, in its own places. */
export function volumePlaces(ofDatabase: boolean): Place<ServiceTab>[] {
  const usage = place('overview', 'Usage')
  return ofDatabase ? [usage] : [usage, place('backups', 'Backups'), place('settings', 'Settings')]
}

/** The place an address asks for, or the first one when this thing has no such place. */
export const openPlace = (places: Place<ServiceTab>[], tab: ServiceTab | undefined): ServiceTab =>
  places.some((p) => p.id === tab) ? tab! : places[0].id

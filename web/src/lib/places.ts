// The places of the dashboard (docs/design/experience.md, "The places"), and where the addresses of
// earlier versions lead: links in old notifications, bookmarks and guides keep working.

export const SETTINGS_PANES = ['you', 'notifications', 'backups', 'domains', 'sources', 'people', 'updates', 'tokens', 'agents', 'sign-in', 'activity'] as const
export type SettingsPane = (typeof SETTINGS_PANES)[number]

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
    workspace: 'people',
  }
  if (SETTINGS_PANES.includes(name as SettingsPane)) return name as SettingsPane
  return old[name ?? ''] ?? 'you'
}

export const PROJECT_PANES = ['general', 'variables', 'environments', 'access', 'webhooks'] as const
export type ProjectPane = (typeof PROJECT_PANES)[number]

export function projectPane(name: string | undefined): ProjectPane {
  const old: Record<string, ProjectPane> = { previews: 'environments', tokens: 'access', danger: 'general' }
  if (PROJECT_PANES.includes(name as ProjectPane)) return name as ProjectPane
  return old[name ?? ''] ?? 'general'
}

export const SERVICE_TABS = ['overview', 'code', 'data', 'deployments', 'files', 'backups', 'logs', 'variables', 'settings'] as const
export type ServiceTab = (typeof SERVICE_TABS)[number]

export function serviceTab(name: unknown): ServiceTab | undefined {
  const old: Record<string, ServiceTab> = { bucket: 'files', database: 'data', metrics: 'overview', terminal: 'overview' }
  if (typeof name !== 'string') return undefined
  return SERVICE_TABS.includes(name as ServiceTab) ? (name as ServiceTab) : old[name]
}

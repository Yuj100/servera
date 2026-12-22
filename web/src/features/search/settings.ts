// Every place and setting by its name, and by what else people call it. A name is written as it stands
// where it leads; the test holds the panes against the ones there are (lib/places.ts).
import type { ProjectPane, ServiceTab, SettingsPane } from '@/lib/places'
import type { Role } from '@/lib/types'

/** Something found by its name or by one of the other words for it. */
export interface Entry {
  name: string
  words: string
}

// ---- the installation -----------------------------------------------------------------------------

/** What a person may open: the installation's panes are its administrator's (ADR 0042). */
export interface Rights {
  admin: boolean
  /** In the workspace that is open. */
  role?: Role
}

export function mayOpen(pane: SettingsPane, { admin, role }: Rights): boolean {
  switch (pane) {
    case 'you':
    case 'tokens':
    case 'agents':
      return true
    case 'people':
      return !!role
    case 'sources':
      return admin || (!!role && role !== 'viewer')
    case 'activity':
      return role === 'owner' || role === 'admin'
    default:
      return admin
  }
}

const e = (name: string, words = ''): Entry => ({ name, words })

/** A pane of Settings: the pane itself, then what is set in it. */
export const INSTALLATION: Record<SettingsPane, [Entry, ...Entry[]]> = {
  you: [
    e('You', 'account profile me'),
    e('Name', 'display name rename'),
    e('Picture', 'avatar photo image'),
    e('Email', 'mail address'),
    e('Password', 'change password reset password'),
    e('Two-step sign-in', '2fa two factor mfa totp authenticator otp recovery codes security'),
    e('Sessions', 'signed in browsers devices sign out everywhere'),
    e('Apps', 'iphone mac mobile phone pair qr'),
  ],
  tokens: [e('API Tokens', 'api key access token personal token cli ci script')],
  agents: [e('Agents', 'ai mcp claude cursor codex copilot gemini windsurf')],
  notifications: [
    e('Notifications', 'alerts channel slack discord telegram email webhook notify'),
    e('Email server', 'smtp mail sender'),
  ],
  backups: [
    e('Backups', 'restore disaster recovery'),
    e('Off-site copy', 'offsite destination s3 sftp r2 b2 minio object storage encrypted'),
    e('Recovery kit', 'recovery key encryption disaster'),
    e('Servera’s database', 'control plane backup'),
  ],
  domains: [
    e('Domains', 'domain dns address hostname https certificate tls ssl'),
    e('Dashboard address', 'panel domain url own domain'),
    e('Addresses of new services', 'base domain wildcard generated domain apps'),
    e('Cloudflare', 'dns tunnel proxy'),
  ],
  sources: [
    e('Sources', 'git repositories images'),
    e('GitHub', 'github app organization repositories'),
    e('Git servers', 'gitlab gitea forgejo bitbucket'),
    e('Registries', 'docker hub ghcr container registry private images credentials'),
  ],
  people: [
    e('People', 'team users workspace'),
    e('Members', 'team users roles owner admin viewer remove leave'),
    e('Invitations', 'invite people add member'),
    e('Workspace name', 'rename workspace'),
    e('Workspace logo', 'picture icon'),
    e('Delete workspace', 'remove workspace'),
  ],
  'sign-in': [
    e('Sign-In', 'login authentication security'),
    e('Identity providers', 'sso single sign on oidc saml openid google okta entra azure microsoft keycloak'),
    e('Passwords', 'disable passwords sso only'),
    e('SCIM', 'provisioning directory sync groups'),
  ],
  activity: [e('Activity Log', 'audit log history')],
  updates: [e('Updates', 'upgrade version release notes changelog')],
}

// ---- a project ------------------------------------------------------------------------------------

export const PROJECT_PLACES = {
  map: e('Services', 'map canvas'),
  logs: e('Logs', 'output errors stdout'),
  health: e('Health', 'metrics observability monitoring usage cpu memory requests traffic latency errors'),
  settings: e('Settings', 'preferences configuration'),
}

/** What is set in a project's panes. The first one of a pane is the pane itself, but for General. */
export const PROJECT: Record<ProjectPane, Entry[]> = {
  general: [
    e('Project name', 'rename project'),
    e('Project logo', 'picture icon image'),
    e('Description'),
    e('Project ID', 'identifier uuid'),
    e('Build logs on GitHub', 'checks pull request public details'),
    e('Move to workspace', 'transfer project'),
    e('Delete project', 'remove project danger'),
  ],
  variables: [e('Shared Variables', 'env environment variables secrets config')],
  environments: [e('Environments', 'staging production rename delete environment'), e('Pull Request Previews', 'pr preview environments branches')],
  access: [e('Access', 'project tokens ci')],
  webhooks: [e('Webhooks', 'events callback http slack discord notify')],
}

// ---- a service ------------------------------------------------------------------------------------

/** What a service is, as far as its places and settings go. */
export interface Kind {
  kind: string
  template: string
  /** repo, image, code, or nothing yet. */
  source: string
  standby?: boolean
}

const app = (s: Kind) => s.kind !== 'database' && s.kind !== 'bucket'
const running = (s: Kind) => s.kind !== 'bucket'
const from = (source: string) => (s: Kind) => app(s) && s.source === source
const engine = (...of: string[]) => (s: Kind) => s.kind === 'database' && !s.standby && of.includes(s.template)
const database = (s: Kind) => s.kind === 'database' && !s.standby

export interface ServiceSetting extends Entry {
  /** The part of its settings it is in (?section=). */
  section: string
  fits: (s: Kind) => boolean
}

const s = (section: string, name: string, words: string, fits: ServiceSetting['fits']): ServiceSetting => ({ section, name, words, fits })

export const SERVICE: ServiceSetting[] = [
  s('general', 'Name', 'rename service', () => true),
  s('source', 'Repository', 'source git github gitlab repo code connect disconnect', from('repo')),
  s('source', 'Image', 'source docker container tag digest registry private', from('image')),
  s('source', 'Source', 'repository image connect', from('')),
  s('source', 'Branch', 'git auto deploy automatic deploys push wait for ci checks actions', from('repo')),
  s('source', 'Root directory', 'monorepo folder path subdirectory', from('repo')),
  s('source', 'Watch paths', 'monorepo ignore glob patterns trigger', from('repo')),
  s('source', 'Runtime', 'bun node python deno go php version', from('code')),
  s('source', 'Scale to zero', 'serverless sleep idle cold start concurrency', from('code')),
  s('source', 'Update automatically', 'auto update newest image maintenance window patch', from('image')),
  s('database', 'Update automatically', 'auto update newest image maintenance window patch', database),
  s('networking', 'Domains', 'public network custom domain address url hostname https tls ssl certificate dns', app),
  s('networking', 'Port', 'listen http target port', app),
  s('networking', 'TCP proxy', 'public port external connect from outside tls', running),
  s('networking', 'Private network', 'internal hostname private dns', running),
  s('build', 'Builder', 'dockerfile railpack nixpacks buildpack static site', from('repo')),
  s('build', 'Dockerfile path', 'docker build file', from('repo')),
  s('build', 'Build command', 'npm run build compile', from('repo')),
  s('build', 'Directory to serve', 'static site public dist spa single page app index', from('repo')),
  s('deploy', 'Start command', 'run cmd entrypoint', app),
  s('deploy', 'Pre-deploy command', 'migrate migrations release before deploy', app),
  s('deploy', 'Healthcheck', 'health check ready liveness probe zero downtime timeout', app),
  s('deploy', 'Cron schedule', 'cron job periodic timer every hour', app),
  s('deploy', 'Restart policy', 'crash always on failure retries', running),
  s('deploy', 'Working directory', 'workdir cwd', app),
  s('deploy', 'User', 'uid gid run as group', app),
  s('deploy', 'Shared memory', 'shm chrome chromium playwright puppeteer', app),
  s('deploy', 'Overlap', 'zero downtime teardown', app),
  s('deploy', 'Draining', 'graceful shutdown sigterm teardown', app),
  s('scale', 'Replicas', 'instances horizontal scaling', app),
  s('scale', 'Memory', 'ram resource limits scale oom gb mb', running),
  s('scale', 'CPU', 'vcpu cores processor resource limits scale', running),
  s('scale', 'Server', 'move to another server node host machine', running),
  s('storage', 'Volume', 'disk persistent storage data mount attach', running),
  s('database', 'Credentials', 'connection string url username user login host', (k) => k.kind === 'database'),
  s('database', 'Password', 'reset password rotate credentials', database),
  s('database', 'Version', 'upgrade major version', engine('postgres', 'redis', 'valkey', 'mysql', 'mariadb')),
  s('database', 'High availability', 'ha standby replica failover', (k) => k.kind === 'database' && k.template === 'postgres'),
  s('database', 'Connection pooling', 'pgbouncer pooler pool max connections', engine('postgres')),
  s('database', 'Extensions', 'pgvector vector postgis timescaledb pg_cron', engine('postgres')),
  s('backups', 'Backup schedule', 'automatic backups daily hourly retention keep', database),
  s('alerts', 'Alerts', 'monitor threshold notify', running),
]

/** What else the places of a service or volume are called; their names come from lib/places.ts. */
export const PLACE_WORDS: Record<ServiceTab, string> = {
  overview: 'metrics status usage cpu memory requests address connection string',
  code: 'files editor function source',
  data: 'tables rows query sql browse keys collections',
  deployments: 'history builds releases rollback roll back previous version',
  files: 'objects upload download browse',
  backups: 'restore point in time recovery pitr snapshot dump',
  logs: 'output errors stdout stderr tail',
  variables: 'env environment variables secrets config',
  settings: 'configuration options',
}

/** A volume's settings, all in its last place. */
export const VOLUME: Entry[] = [e('Mount path', 'folder directory attach'), e('Server', 'move to another server node machine')]

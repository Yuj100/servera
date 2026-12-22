// The audit log's entries as sentences (ADR 0054): "created service api", "changed the variables of
// api". An action is "noun.verb" (service.create, database.standby.add); the ones whose words do
// not read well by rule have their own sentence here, the rest are built from the two parts.
import type { AuditEntry } from './types'

/** Whole sentences, for actions the rule would word badly. "{t}" is the target's name. */
const SENTENCES: Record<string, string> = {
  'service.config.update': 'changed the settings of {t}',
  'service.changes.discard': 'discarded the changes to {t}',
  'service.image_update': 'updated the image of {t}',
  'service.exec': 'ran a command in {t}',
  'service.move': 'moved {t} to another server',
  'variables.update': 'changed the variables of {t}',
  'shared_variables.update': 'changed the shared variables of {t}',
  'deployment.create': 'deployed {t}',
  'deployment.restart': 'restarted {t}',
  'deployment.cancel': 'cancelled a deployment of {t}',
  'deployment.upload': 'uploaded code to {t}',
  'cron.run': 'ran the cron job {t}',
  'project.arrange': 'arranged the canvas of {t}',
  'project.import.railway': 'imported {t} from Railway',
  'project.move': 'moved {t} to another workspace',
  'project.logo': 'changed the logo of {t}',
  'user.avatar': 'changed their picture',
  'user.avatar.delete': 'removed their picture',
  'project.logo.delete': 'removed the logo of {t}',
  'compose.import': 'imported a Compose file into {t}',
  'stack.create': 'added the template {t}',
  'previews.update': 'changed the pull request previews of {t}',
  'migration.copy': 'copied data from Railway into {t}',
  'migration.finish': 'finished the move from Railway of {t}',
  'migration.token.forget': 'removed the Railway token of {t}',
  'database.query.write': 'ran a writing query on {t}',
  'database.rows.change': 'changed rows in {t}',
  'database.password_rotate': 'rotated the password of {t}',
  'database.pitr': 'restored {t} to a point in time',
  'database.rebuild': 'rebuilt {t}',
  'database.rebuild.finish': 'finished the rebuild of {t}',
  'database.rebuild.rollback': 'rolled back the rebuild of {t}',
  'database.standby.add': 'added a standby to {t}',
  'database.standby.remove': 'removed the standby of {t}',
  'database.standby.promote': 'promoted the standby of {t}',
  'database.takeover.on': 'turned on automatic takeover for {t}',
  'database.takeover.off': 'turned off automatic takeover for {t}',
  'database.update_image': 'changed the image of {t}',
  'database.extension': 'changed the extensions of {t}',
  'database.import': 'imported data into {t}',
  'backup.create': 'backed up {t}',
  'backup.base.create': 'took a base backup of {t}',
  'backup.restore': 'restored a backup of {t}',
  'backup.download': 'downloaded a backup of {t}',
  'backup.delete': 'deleted a backup of {t}',
  'backup.drill': 'tested a restore of {t}',
  'bucket.credentials.reset': 'reset the credentials of {t}',
  'bucket.mirror': 'copied the bucket {t} off-site',
  'bucket.restore': 'restored the bucket {t}',
  'domain.cloudflare.apply': 'set up {t} on Cloudflare',
  'domain.cloudflare.proxy': 'changed Cloudflare’s proxy for {t}',
  'domain.cloudflare.revert': 'undid the Cloudflare setup of {t}',
  'node.drain': 'drained the server {t}',
  'node.token.rotate': 'gave the server {t} a new join token',
  'workspace.invite': 'invited {t}',
  'workspace.invite.revoke': 'revoked an invitation to {t}',
  'workspace.invite.accept': 'joined {t}',
  'workspace.invite.decline': 'declined an invitation to {t}',
  'workspace.member.remove': 'removed a member of {t}',
  'workspace.member.role': 'changed a member’s role in {t}',
  'workspace.github': 'changed the Git accounts of {t}',
  'workspace.logo': 'changed the logo of {t}',
  'workspace.logo.delete': 'removed the logo of {t}',
  'github.app.create': 'connected the GitHub App',
  'github.app.disconnect': 'disconnected the GitHub App',
  'github.app.manifest': 'started setting up the GitHub App',
  'settings.recovery_key.reveal': 'revealed the recovery key',
  'settings.recovery_kit.saved': 'confirmed the recovery kit is saved',
  'settings.offsite_notice': 'dismissed the off-site backup notice',
  'settings.smtp': 'changed the email server',
  'settings.backup_target.update': 'changed the off-site backup target',
  'settings.backup_target.delete': 'removed the off-site backup target',
  'settings.cloudflare.save': 'connected Cloudflare',
  'settings.cloudflare.delete': 'disconnected Cloudflare',
  'control_plane.backup': 'backed up Servera’s own database',
  'system.upgrade': 'started an upgrade of Servera',
  'system.upgrade_nodes': 'started upgrading the servers',
  'system.image_gc': 'cleaned up unused images',
  'system.volume_gc': 'cleaned up unused volumes',
  'registry.create': 'added registry credentials for {t}',
  'registry.update': 'changed the registry credentials for {t}',
  'registry.delete': 'removed the registry credentials for {t}',
  'dashboard.update': 'changed the dashboard of {t}',
}

const VERBS: Record<string, string> = {
  create: 'created',
  delete: 'deleted',
  update: 'changed',
  rename: 'renamed',
  restart: 'restarted',
  cancel: 'cancelled',
  add: 'added',
  remove: 'removed',
  move: 'moved',
  run: 'ran',
  restore: 'restored',
  revoke: 'revoked',
  action: 'acted on',
}

const NOUNS: Record<string, string> = {
  service: 'service',
  deployment: 'deployment of',
  domain: 'domain',
  tcp_proxy: 'TCP proxy of',
  volume: 'volume',
  webhook: 'webhook',
  monitor: 'monitor',
  environment: 'environment',
  project: 'project',
  node: 'server',
  notification_channel: 'notification channel',
  git: 'Git connection',
  workspace: 'workspace',
  database: 'database',
  token: 'API token',
}

/** "created service api", "changed the settings of api": the entry after its actor. */
export function auditSentence(e: AuditEntry): string {
  const name = e.targetName || ''
  const whole = SENTENCES[e.action]
  if (whole) return whole.replace('{t}', name || 'it').trim()
  const parts = e.action.split('.')
  const verb = VERBS[parts[parts.length - 1]] ?? parts[parts.length - 1].replace(/_/g, ' ')
  const noun = NOUNS[parts.slice(0, -1).join('_')] ?? NOUNS[parts[0]] ?? parts.slice(0, -1).join(' ').replace(/_/g, ' ')
  return [verb, noun, name].filter(Boolean).join(' ')
}

/** Who did it, as a person reads it. */
export function auditActor(e: AuditEntry): string {
  if (e.actor.kind === 'system') return 'Servera'
  const who = e.actor.name || e.actor.email || 'Someone'
  return e.actor.kind === 'token' ? `${who} (API token)` : e.actor.kind === 'agent' ? `${who}’s agent` : who
}

/** The filter's categories: the first part of the actions they hold. */
export const AUDIT_CATEGORIES: Array<[string, string]> = [
  ['', 'Everything'],
  ['service', 'Services'],
  ['deployment', 'Deployments'],
  ['variables', 'Variables'],
  ['shared_variables', 'Shared variables'],
  ['domain', 'Domains'],
  ['database', 'Databases'],
  ['backup', 'Backups'],
  ['environment', 'Environments'],
  ['project', 'Projects'],
  ['workspace', 'Workspace and members'],
  ['registry', 'Registries'],
]

/** The installation's own categories, for its administrator. */
export const INSTALLATION_CATEGORIES: Array<[string, string]> = [
  ['node', 'Servers'],
  ['settings', 'Installation settings'],
  ['system', 'Upgrades and clean-ups'],
]

import type { CanvasService, Deployment, ServiceState } from './types'

/**
 * What a service has changed since its deployment, waiting for the next deploy
 * (experience.md, "Change"). Shown in blue wherever the service appears.
 */
export interface PendingChanges {
  any: boolean
  /** Variables are among them. */
  variables: boolean
  /** How many changes wait: variables and settings sections, at least one when any. */
  count: number
}

const none: PendingChanges = { any: false, variables: false, count: 0 }

export function pendingChanges(item: CanvasService): PendingChanges {
  const d = item.deployment
  if (!d || d.status === 'removed' || item.service.kind === 'bucket') return none
  const pick = (c: CanvasService['config']) =>
    JSON.stringify({ source: c.source, build: c.build, deploy: c.deploy, networking: c.networking })
  // The server knows best (it also counts the start libraries of declared extensions).
  const settings = item.settingsChanged ?? pick(item.config) !== pick(d.config)
  const variables = item.variablesChanged
  if (!settings && !variables) return none
  return { any: true, variables, count: Math.max(item.changes ?? 0, Number(settings) + Number(variables)) }
}

/**
 * A service with a deployment that just started, as the server will tell of it: at work, and what was
 * changed goes along. The one that runs stays its deployment until the new one is live.
 */
export function withStarted(item: CanvasService, d: Deployment): CanvasService {
  const runs = item.deployment && item.deployment.status !== 'removed'
  const started = { ...item, ...(runs ? { next: d } : { deployment: d }), state: { ...item.state, doing: d.status as ServiceState['doing'] } }
  // An older one deployed again takes only some of the changes; which, the server says. One that is put back takes all of them away.
  if (d.trigger === 'redeploy') return started
  return { ...started, variablesChanged: false, settingsChanged: false, changes: 0 }
}

import type { CanvasService } from './types'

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

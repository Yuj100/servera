// A service's settings by their paths, and what of them is not deployed yet.
import type { CanvasService, ServiceConfig } from '@/lib/types'

type Leaf = string | number | boolean | readonly unknown[]
type PathOf<T> = {
  [K in keyof T & string]-?: NonNullable<T[K]> extends Leaf ? K : K | `${K}.${PathOf<NonNullable<T[K]>>}`
}[keyof T & string]
type At<T, P extends string> = P extends `${infer K}.${infer Rest}` ? (K extends keyof T ? At<NonNullable<T[K]>, Rest> : never) : P extends keyof T ? T[P] : never

/** A setting's path, as the server names it in a change: "deploy.resources.memoryMB". */
export type SettingPath = Extract<PathOf<ServiceConfig>, `${string}.${string}`>
export type SettingValue<P extends SettingPath> = At<ServiceConfig, P>

/** Changes the settings as they are when it is saved, which may be more than what this page showed. */
export type Edit = (config: ServiceConfig) => ServiceConfig

export function valueAt<P extends SettingPath>(config: ServiceConfig, path: P): SettingValue<P> | undefined {
  let at: unknown = config
  for (const key of path.split('.')) at = (at as Record<string, unknown> | null | undefined)?.[key]
  return (at ?? undefined) as SettingValue<P> | undefined
}

function put(at: unknown, [key, ...rest]: string[], value: unknown): Record<string, unknown> {
  const from = (at ?? {}) as Record<string, unknown>
  return { ...from, [key]: rest.length ? put(from[key], rest, value) : value }
}

export function withValue<P extends SettingPath>(config: ServiceConfig, path: P, value: SettingValue<P> | undefined): ServiceConfig {
  return put(config, path.split('.'), value) as unknown as ServiceConfig
}

/** What the server does with a setting that is not set, where a set value can say the same. */
const defaults: Partial<Record<SettingPath, unknown>> = {
  'deploy.replicas': 1,
  'deploy.restartPolicy': 'on-failure',
  'deploy.maxRestarts': 10,
  'deploy.healthcheckTimeout': 300,
  'deploy.drainSeconds': 10,
  'deploy.shmSizeMB': 64,
  'deploy.pageCheck': true,
  'backup.retentionDays': 14,
  'source.mode': 'http',
  'source.request.method': 'GET',
  'source.request.timeoutSeconds': 30,
}

// As the server reads it (changesets.go, isUnsetAt), but for an overlap of 0 seconds, which is a value.
const unset = (path: SettingPath, v: unknown) =>
  v == null || v === '' || (v === false && defaults[path] !== true) || (v === 0 && path !== 'deploy.overlapSeconds') || (typeof v === 'object' && Object.keys(v).length === 0)

/** Whether a switch is on, which may be what it is before anybody touched it. */
export const isOn = (config: ServiceConfig, path: SettingPath): boolean => (valueAt(config, path) ?? defaults[path]) === true

/** Whether a setting has a value of its own: a default someone wrote down is not one. */
export function isSet(config: ServiceConfig, path: SettingPath): boolean {
  const v = valueAt(config, path)
  return !unset(path, v) && v !== defaults[path]
}

function same(a: ServiceConfig, b: ServiceConfig, path: SettingPath): boolean {
  if (!isSet(a, path) && !isSet(b, path)) return true
  return JSON.stringify(valueAt(a, path)) === JSON.stringify(valueAt(b, path))
}

/** Whether it only sends a request (ADR 0118): nothing listens, and no files are kept. A directory deployed over it runs instead. */
export const onlySends = (config: ServiceConfig, node: Pick<CanvasService, 'deployment'>): boolean => config.source.type === 'http' && !node.deployment?.source.upload

/** The settings of the running deployment, or of the one on its way; none before the first. */
export function deployedConfig(node: CanvasService): ServiceConfig | undefined {
  const d = node.next ?? node.deployment
  return d && d.status !== 'removed' ? d.config : undefined
}

/** Saved, but not what runs. Before the first deployment everything waits, so nothing stands out. */
export function isWaiting(config: ServiceConfig, deployed: ServiceConfig | undefined, path: SettingPath): boolean {
  return !!deployed && !same(config, deployed, path)
}

/**
 * A default that was edited and put back is written as the deployment has it (set to 10, or not set),
 * so that it is no change. A switch that is on by itself is said to be on: the server takes silence
 * for "leave it as it is".
 */
export function putBack(config: ServiceConfig, deployed: ServiceConfig | undefined): ServiceConfig {
  if (!deployed) return config
  return (Object.keys(defaults) as SettingPath[]).reduce(
    (c, path) => (same(c, deployed, path) && valueAt(c, path) !== valueAt(deployed, path) && (defaults[path] !== true || valueAt(c, path) == null) ? withValue(c, path, valueAt(deployed, path)) : c),
    config,
  )
}

/** Built from a repository instead: what kept its image up to date goes with the image. */
export const fromRepo = (c: ServiceConfig, repo: string, branch: string): ServiceConfig => ({
  ...c,
  source: { ...c.source, type: 'repo', repo, branch, image: '', autoUpdate: undefined, autoDeploy: true },
})

/** Left without a source, and without what was set for the one it had. */
export const disconnected = (c: ServiceConfig): ServiceConfig => ({
  ...c,
  source: { ...c.source, type: '', repo: '', branch: '', image: '', autoUpdate: undefined, autoDeploy: false, waitForCI: undefined, rootDir: undefined, watchPaths: undefined },
})

// The update window is the server's own (ADR 0053): it applies when it is saved. Saying that the page
// check is on changes nothing.
const deploys = ({ source, build, deploy, networking }: ServiceConfig) =>
  JSON.stringify([{ ...source, autoUpdate: undefined }, build, { ...deploy, pageCheck: deploy.pageCheck === false ? false : undefined }, networking])

/** Whether a deploy would change anything, as the server says it (configSections in changes.go): both as it sent them. */
export const anyWaiting = (config: ServiceConfig, deployed: ServiceConfig): boolean => deploys(config) !== deploys(deployed)

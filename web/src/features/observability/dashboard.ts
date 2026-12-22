import type { BlockKind, DashboardBlock, ObsMetric } from '@/lib/types'
import { METRICS } from './metrics'

/*
 * What stands on Health (docs/guides/observability.md): four charts of its own, until someone arranges
 * others. What is arranged is saved for the environment, as a list of blocks.
 */

/** What can be added, in the order of the menu; the first are charts. */
export const KINDS: BlockKind[] = ['requests', 'latency', 'errors', 'cpu', 'memory', 'disk', 'egress', 'ingress', 'usage', 'logs', 'http_logs']

export const isMetric = (kind: BlockKind): kind is ObsMetric => kind in METRICS

const NAMES: Partial<Record<BlockKind, string>> = { usage: 'Usage', logs: 'Logs', http_logs: 'Latest requests' }

/** What a block is called when nobody gave it a name. */
export function nameOf(b: Pick<DashboardBlock, 'kind' | 'errorsOnly'>): string {
  if (isMetric(b.kind)) return METRICS[b.kind].name
  return b.kind === 'logs' && b.errorsOnly ? 'Errors' : NAMES[b.kind]!
}

/** The same in a menu, where every word has a capital. */
export const inMenu = (name: string) => name.replace(/ [a-z]/g, (c) => c.toUpperCase())

/** The names blocks were saved with before they had the ones they have now. */
const OLD: Record<BlockKind, string[]> = {
  usage: ['Resource Usage'],
  cpu: ['CPU Usage'],
  memory: ['Memory Usage'],
  egress: ['Network Egress'],
  ingress: ['Network Ingress'],
  disk: ['Disk Usage'],
  requests: ['HTTP Requests'],
  errors: ['HTTP 5xx Rate'],
  latency: ['HTTP Latency'],
  logs: ['Logs', 'Error Logs', 'Errors'],
  http_logs: ['HTTP Logs'],
}

/** Whether a person gave the block its name. */
export const isNamed = (b: DashboardBlock) => !!b.title && b.title !== nameOf(b) && !OLD[b.kind].includes(b.title)

export const titleOf = (b: DashboardBlock) => (isNamed(b) ? b.title : nameOf(b))

const block = (kind: BlockKind): DashboardBlock => ({ id: kind, kind, title: nameOf({ kind }) })

const WITH_DOMAINS: BlockKind[] = ['requests', 'latency', 'cpu', 'memory']
const WITHOUT: BlockKind[] = ['cpu', 'memory']
/** What "Start with a Simple Dashboard" once saved in one press, before Health drew itself. */
const SIMPLE: BlockKind[] = ['usage', 'logs', 'cpu', 'memory', 'egress', 'disk', 'requests', 'latency']

/** The charts Health draws by itself: how it is used and what it uses. Without a domain nobody asks it anything. */
export const standard = (domains: boolean): DashboardBlock[] => (domains ? WITH_DOMAINS : WITHOUT).map(block)

/** Whether nobody arranged anything here, or put everything back. */
export function drawsItself(blocks: DashboardBlock[]): boolean {
  const untouched = blocks.every((b) => !isNamed(b) && !b.description && !b.services?.length && !b.wide && !b.query && !b.status)
  const kinds = blocks.map((b) => b.kind).join()
  return untouched && [[], WITH_DOMAINS, WITHOUT, SIMPLE].some((k) => k.join() === kinds)
}

/** Puts a block at a place among the others. */
export function moved(blocks: DashboardBlock[], id: string, to: number): DashboardBlock[] {
  const it = blocks.find((b) => b.id === id)
  if (!it) return blocks
  const rest = blocks.filter((b) => b !== it)
  return [...rest.slice(0, to), it, ...rest.slice(to)]
}

/** A block to add: named for what it shows, with an id none of the others has. */
export function added(blocks: DashboardBlock[], kind: BlockKind): DashboardBlock {
  let n = blocks.length + 1
  while (blocks.some((b) => b.id === `${kind}-${n}`)) n++
  return { ...block(kind), id: `${kind}-${n}` }
}

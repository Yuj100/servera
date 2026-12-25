// What stands on the screen for a page of an extension. The components draw this and nothing else, and the
// test writes the shared outline from it: what is left out here is missing in both.
import type { Tone } from '@/components/Pane'
import { bytes, count, duration, latency, percent } from '@/lib/format'
import { FIRST_PAGE, type ExtensionView, type ViewBlock, type ViewButton, type ViewPlace, type ViewRow, type ViewState, type ViewValue } from '@/lib/extensions'
import type { ChartSeries } from '@/features/observability/TimeChart'

export interface State {
  tone: Tone
  busy: boolean
  text?: string
  note?: string
}

/** Where a row leads: a page of the extension, a place in Servera, or out of it. */
export type Way =
  | { to: 'page'; page: string }
  | { to: 'service' | 'deployment' | 'project'; projectId: string; environmentId?: string; serviceId?: string; deploymentId?: string }
  | { to: 'link'; url: string }

export interface Row {
  id: string
  title: string
  state?: State
  note?: string
  value?: ViewValue
  way?: Way
  press?: ViewButton
  menu: ViewButton[]
}

/** What an axis counts, and how a value is said. */
export interface Measure {
  unit: 'count' | 'bytes' | 'percent' | 'ms'
  format: (v: number) => string
}

export type Block = { id: string; title?: string } & (
  | { kind: 'rows'; rows: Row[]; add?: ViewButton; empty: string }
  | { kind: 'figures'; items: Array<{ label: string; value: ViewValue }> }
  | { kind: 'chart'; times: string[]; stepMs: number; measure: Measure; series: ChartSeries[] }
  | { kind: 'log'; lines: string[] }
)

export interface Screen {
  page: string
  title: string
  /** The page that Back leads to; none on the first. */
  under?: string
  state?: State
  main?: ViewButton
  second?: ViewButton
  menu: ViewButton[]
  blocks: Block[]
}

const TONES: readonly string[] = ['success', 'warning', 'danger', 'neutral'] satisfies Tone[]

/** A tone this dashboard does not know is nothing special. */
export const toneOf = (tone: string): Tone => (TONES.includes(tone) ? (tone as Tone) : 'neutral')

const stateOf = (s: ViewState | undefined): State | undefined => s && { tone: toneOf(s.tone), busy: s.busy, text: s.text || undefined, note: s.note || undefined }

export function wayOf(p: ViewPlace | undefined): Way | undefined {
  if (p?.page) return { to: 'page', page: p.page }
  // Checked by the server too; an address that is a program would run as this dashboard.
  if (p?.url) return /^https?:\/\//i.test(p.url) ? { to: 'link', url: p.url } : undefined
  if (!p?.projectId) return undefined
  const { projectId, environmentId, serviceId, deploymentId } = p
  return { to: deploymentId ? 'deployment' : serviceId ? 'service' : 'project', projectId, environmentId, serviceId, deploymentId }
}

/** What destroys comes last. */
const menuOf = (menu: ViewButton[] | undefined): ViewButton[] => [...(menu ?? [])].sort((a, b) => Number(!!a.danger) - Number(!!b.danger))

const rowOf = (r: ViewRow): Row => ({
  id: r.id,
  title: r.title,
  state: stateOf(r.state),
  note: r.note || undefined,
  value: r.value,
  way: wayOf(r.open),
  press: r.press,
  menu: menuOf(r.menu),
})

const MEASURES: Record<string, Measure> = {
  count: { unit: 'count', format: count },
  bytes: { unit: 'bytes', format: bytes },
  percent: { unit: 'percent', format: percent },
  // Seconds are drawn as milliseconds, which is what the axis of a time counts.
  seconds: { unit: 'ms', format: (ms) => (ms < 60_000 ? latency(ms) : duration(ms)) },
}

function chartOf(b: ViewBlock): Block {
  const from = Date.parse(b.from ?? '')
  const stepMs = (b.step || 60) * 1000
  const longest = Math.max(0, ...(b.series ?? []).map((s) => s.values.length))
  const scale = b.unit === 'seconds' ? 1000 : 1
  return {
    id: b.id,
    title: b.title || undefined,
    kind: 'chart',
    stepMs,
    measure: MEASURES[b.unit ?? ''] ?? MEASURES.count,
    times: Number.isNaN(from) ? [] : Array.from({ length: longest }, (_, i) => new Date(from + i * stepMs).toISOString()),
    series: (b.series ?? []).map((s, i) => ({ id: `${i}`, name: s.name, slot: i + 1, values: s.values.map((v) => (v === null ? null : v * scale)) })),
  }
}

function blockOf(b: ViewBlock): Block[] {
  const of = { id: b.id, title: b.title || undefined }
  switch (b.kind) {
    case 'rows':
      return [{ ...of, kind: 'rows', rows: (b.rows ?? []).map(rowOf), add: b.add, empty: b.empty || (b.add ? '' : 'Nothing here') }]
    case 'figures':
      return [{ ...of, kind: 'figures', items: b.items ?? [] }]
    case 'chart':
      return [chartOf(b)]
    case 'log':
      return [{ ...of, kind: 'log', lines: b.lines ?? [] }]
  }
  // The server sends no kind above the level that was asked for.
  return []
}

export const screenOf = (v: ExtensionView): Screen => ({
  page: v.page,
  title: v.title,
  under: v.under || (v.page === FIRST_PAGE ? undefined : FIRST_PAGE),
  state: stateOf(v.state),
  main: v.main,
  second: v.second,
  menu: menuOf(v.menu),
  blocks: v.blocks.flatMap(blockOf),
})

/** Whether pressing it opens a dialog first. */
export const asks = (b: ViewButton): boolean => !!b.confirm || !!b.fields?.length

/** The button itself, wherever it stands on its page. */
export const buttonId = (b: ViewButton): string => [b.block, b.row, b.action].map((p) => p ?? '').join('/')

/** Where its result is said: at the head of the page, at a row, or at the end of a block. */
export const placeId = (b: Pick<ViewButton, 'block' | 'row'>): string => [b.block, b.row].map((p) => p ?? '').join('/')

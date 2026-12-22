import { settingIsCode, settingLabel, settingValue, unsetValue } from '@/lib/changes'
import type { EnvComparison, EnvSyncRequest, Environment } from '@/lib/types'

/** Something two environments have differently, as Sync lists it. */
export interface Difference {
  id: string
  name: string
  /** What the server calls it: a setting's path or a variable's key. */
  path?: string
  key?: string
  /** What copying does, where there are no values to show: variables are secrets. */
  word?: string
  /** A setting: what this environment has, and what it would get. Null is left alone, which comes to `unset`. */
  values?: { now: string | null; next: string | null; unset: string; code: boolean }
  /** Its value cannot be read, so it cannot be copied either. */
  sealed?: boolean
  /** Copied unless it is left out. */
  suggested: boolean
}

/** One service, or the variables all of them share. */
export interface Part {
  id: string
  name: string
  rows: Difference[]
}

const SHARED = 'shared'
const words: Record<EnvComparison['shared'][number]['change'], string> = { added: 'Added', changed: 'Edited', removed: 'Deleted' }

export function partsOf({ services, shared }: EnvComparison): Part[] {
  const variables = (id: string, list: EnvComparison['shared']): Difference[] =>
    list.map((v) => ({ id: `${id}/key/${v.key}`, name: v.key, key: v.key, word: words[v.change], sealed: v.sealed, suggested: v.suggested }))
  return [
    ...services.map((s) => ({
      id: s.serviceId,
      name: s.name,
      rows: [
        ...s.settings.map((d) => ({
          id: `${s.serviceId}/path/${d.path}`,
          name: settingLabel(d.path),
          path: d.path,
          // A function's code is known here by its fingerprint only.
          ...(d.path === 'source.bundle' ? { word: words.changed } : { values: { now: settingValue(d.path, d.to), next: settingValue(d.path, d.from), unset: unsetValue(d.path), code: settingIsCode(d.path) } }),
          suggested: d.suggested,
        })),
        ...variables(s.serviceId, s.variables),
      ],
    })),
    { id: SHARED, name: 'Shared Variables', rows: variables(SHARED, shared) },
  ].filter((p) => p.rows.length > 0)
}

const rowsOf = (parts: Part[]) => parts.flatMap((p) => p.rows.filter((r) => !r.sealed))

/** What is chosen before anyone touches it. */
export const suggestedOf = (parts: Part[]): ReadonlySet<string> => new Set(rowsOf(parts).flatMap((r) => (r.suggested ? [r.id] : [])))

/** Whether a part is copied as a whole, partly or not at all. */
export function takenOf(part: Part, chosen: ReadonlySet<string>): 'all' | 'some' | 'none' {
  const rows = rowsOf([part])
  const n = rows.filter((r) => chosen.has(r.id)).length
  return n === 0 ? 'none' : n === rows.length ? 'all' : 'some'
}

/** Takes a part as a whole, or, when all of it is taken, leaves it out. */
export function togglePart(part: Part, chosen: ReadonlySet<string>): ReadonlySet<string> {
  const ids = rowsOf([part]).map((r) => r.id)
  const next = new Set(chosen)
  if (takenOf(part, chosen) === 'all') ids.forEach((id) => next.delete(id))
  else ids.forEach((id) => next.add(id))
  return next
}

export function toggleOne(id: string, chosen: ReadonlySet<string>): ReadonlySet<string> {
  const next = new Set(chosen)
  if (!next.delete(id)) next.add(id)
  return next
}

/** What is sent for the chosen ones that still differ, and how many they are. */
export function requestOf(parts: Part[], chosen: ReadonlySet<string>): { count: number; body: Pick<EnvSyncRequest, 'services' | 'shared'> } {
  const taken = parts.map((p) => ({ id: p.id, rows: rowsOf([p]).filter((r) => chosen.has(r.id)) })).filter((p) => p.rows.length > 0)
  const keys = (rows: Difference[]) => rows.flatMap((r) => r.key ?? [])
  return {
    count: taken.reduce((n, p) => n + p.rows.length, 0),
    body: {
      services: taken.filter((p) => p.id !== SHARED).map((p) => ({ serviceId: p.id, paths: p.rows.flatMap((r) => r.path ?? []), keys: keys(p.rows) })),
      shared: taken.filter((p) => p.id === SHARED).flatMap((p) => keys(p.rows)),
    },
  }
}

/** The environments one can copy from: the project's own, then its previews. */
export function sourcesFor(environments: Environment[], target: Environment): Environment[] {
  const others = environments.filter((e) => e.id !== target.id)
  return [...others.filter((e) => !e.preview), ...others.filter((e) => e.preview)]
}

/** An environment in a sentence: a preview by its pull request's number. */
export const shortName = (e: Environment) => (e.preview ? `#${e.preview.number}` : e.name)

import { changeCount, settingIsCode, settingLabel, settingLang, settingValues, unsetValue } from '@/lib/changes'
import { serviceOf, wholeReference } from '@/lib/references'
import type { Lang } from '@/lib/syntax'
import type { CanvasService, EnvironmentChanges, VariableChange } from '@/lib/types'

/** One change that waits for a deploy, as Review shows it. */
export interface ReviewRow {
  id: string
  name: string
  /** A variable: its name is code, and its values are secrets, so only what happened to it is said, or where it leads. */
  variable?: boolean
  word?: string
  /** A setting, or what a reference leads to: what runs now, and what will. Null is left alone, which comes to `unset`. */
  values?: { now: string | null; next: string | null; unset?: string; code: boolean; lang?: Lang }
  by?: string
  at?: string
  /** What takes it back. Without it, only another edit does. */
  undo?: { keys?: string[]; paths?: string[] }
}

export interface ReviewService {
  id: string
  name: string
  rows: ReviewRow[]
}

export interface Review {
  /** Services with changes of their own. */
  services: ReviewService[]
  /** What changed for every service that uses it, once each. */
  shared: ReviewRow[]
  /** Services that are only deployed for the shared variables' sake. */
  others: Array<{ id: string; name: string }>
  count: number
}

const words: Record<VariableChange['change'], string> = { added: 'Added', edited: 'Edited', removed: 'Deleted' }

/** Parts of a configuration the server names only as a whole. */
const sections: Record<string, string> = { database: 'Extensions loaded at start', backup: 'Point-in-time recovery' }

type Named = { name: string; slug: string }

/** A variable that leads somewhere else now: to which service, and to which of its variables where that is another one too. */
function ledTo({ from, to }: VariableChange, services: Named[]): ReviewRow['values'] {
  const [was, is] = [from, to].map((v) => wholeReference(v ?? ''))
  if (!was || !is) return undefined
  const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()
  const nameOf = (scope: string) => (same(scope, 'shared') ? 'Shared' : serviceOf(services, scope)?.name ?? scope)
  const say = ({ scope, key }: typeof was) => (!scope ? key : was.key === is.key ? nameOf(scope) : `${nameOf(scope)} ${key}`)
  const [now, next] = [say(was), say(is)]
  // The same place, written in another way.
  return now === next ? undefined : { now, next, code: false }
}

/** What a setting is now and what it will be, as a row shows the two. */
export function valuesOf(path: string, from: unknown, to: unknown) {
  const [now, next] = settingValues(path, from, to)
  return { now, next, unset: unsetValue(path), code: settingIsCode(path), lang: settingLang(path) }
}

/** `services` are those of the environment, whose names a reference is said with. */
export function reviewOf(changes: EnvironmentChanges['services'], named: Named[] = []): Review {
  const services: ReviewService[] = []
  const others: Review['others'] = []
  const shared = new Map<string, ReviewRow>()
  for (const { service, changes: c } of changes) {
    const rows: ReviewRow[] = [
      ...c.fields.map((f) => ({
        id: `setting:${f.path}`,
        name: settingLabel(f.path),
        // A function's code is known here by its fingerprint only.
        ...(f.path === 'source.bundle' ? { word: words.edited } : { values: valuesOf(f.path, f.from, f.to) }),
        by: f.by,
        at: f.at,
        undo: { paths: [f.path] },
      })),
      ...c.settings.filter((s) => s in sections).map((s) => ({ id: `section:${s}`, name: sections[s], word: 'Changed', undo: { paths: [s] } })),
      ...c.variables.map((v) => ({
        id: `variable:${v.key}`,
        name: v.key,
        variable: true,
        word: words[v.change],
        values: ledTo(v, named),
        by: v.by,
        at: v.at,
        // A deployment from before its variables were kept has nothing to go back to.
        undo: c.variablesRestorable ? { keys: [v.key] } : undefined,
      })),
    ]
    for (const v of c.shared) {
      if (!shared.has(v.key)) shared.set(v.key, { id: `shared:${v.key}`, name: v.key, variable: true, word: words[v.change], values: ledTo(v, named), by: v.by, at: v.at })
    }
    if (rows.length > 0) services.push({ id: service.id, name: service.name, rows })
    else if (changeCount(c) > 0) others.push({ id: service.id, name: service.name })
  }
  const all = [...shared.values()].sort((a, b) => a.name.localeCompare(b.name))
  return { services, shared: all, others, count: services.reduce((n, s) => n + s.rows.length, all.length) }
}

/**
 * Whether the listed changes are the ones the canvas counts. An edit reaches the canvas first; until
 * the list has it too, its count is an old one.
 */
export function isInStep(waiting: CanvasService[], changes: EnvironmentChanges['services']): boolean {
  return waiting.every((w) => {
    const entry = changes.find((e) => e.service.id === w.service.id)
    return !!entry && changeCount(entry.changes) === w.changes
  })
}

/** Who made these changes, or most of them, and when they last did. The others are named beside theirs. */
export function authorOf(rows: ReviewRow[]): { by: string; at?: string } | null {
  const made = new Map<string, ReviewRow[]>()
  for (const r of rows) if (r.by) made.set(r.by, [...(made.get(r.by) ?? []), r])
  const [most] = [...made].sort((a, b) => b[1].length - a[1].length)
  if (!most) return null
  return { by: most[0], at: most[1].map((r) => r.at ?? '').sort().at(-1) || undefined }
}

/** What Discard All puts back, service by service; `kept` are the changes that have no way back. */
export function discardAll({ services, shared }: Review) {
  const undo = services
    .map((s) => ({
      serviceId: s.id,
      name: s.name,
      keys: s.rows.flatMap((r) => r.undo?.keys ?? []),
      paths: s.rows.flatMap((r) => r.undo?.paths ?? []),
    }))
    .filter((s) => s.keys.length + s.paths.length > 0)
  return {
    undo,
    count: undo.reduce((n, s) => n + s.keys.length + s.paths.length, 0),
    kept: [...services.flatMap((s) => s.rows.filter((r) => !r.undo)), ...shared].map((r) => r.name),
  }
}

/**
 * What a list of variables shows and what an edit does to it. Pure functions, no React.
 */
import { parseDotenv, toDotenv, type ParsedEnv } from '@/lib/dotenv'
import { pluralize } from '@/lib/format'
import { alike, missing, referenceCandidates, refPath, repair, scopeService, splitReferences, type Reference } from '@/lib/references'
import type { Deleted, ExtensionVariables, References, Variable, VariableChange, VariablesPatch } from '@/lib/types'

export interface VariableList {
  variables: Variable[]
  /** What the app gets, with every reference followed; a shared variable's is not known here. */
  resolved: Record<string, string>
  /** Names whose value nobody may read: the sealed ones, and those that lead to one (ADR 0051). */
  unreadable: string[]
  provided: string[]
  /** Those that extensions added (ADR 0129), which change them themselves. */
  extensions?: ExtensionVariables[]
  /** The shared ones it receives too, by name; its own of the same name wins. */
  shared?: string[]
  /** Names somebody said are meant to be public: no deployment is held back for them (ADR 0105). */
  public?: string[]
  /** What the server could not follow, in its words. None: it was not asked (shared variables). */
  warnings?: string[]
  /** What waits for a deploy, by name. */
  changes: Record<string, VariableChange>
}

const byName = (a: { key: string }, b: { key: string }) => a.key.localeCompare(b.key)

/** The names a service receives that are neither its own nor from Servera or an extension: those its project shares. */
export function sharedIn({ variables, resolved, sealed, provided, extensions = [] }: { variables: Variable[]; resolved: Record<string, string>; sealed: string[]; provided: string[]; extensions?: ExtensionVariables[] }): string[] {
  const others = new Set([...variables.map((v) => v.key), ...provided, ...extensions.flatMap((x) => x.variables)])
  return [...new Set([...Object.keys(resolved), ...sealed])].filter((name) => !others.has(name)).sort((a, b) => a.localeCompare(b))
}

/** Whether a value follows others, or stands for itself. */
export const leads = (value: string) => splitReferences(value).some((p) => p.ref)

/**
 * The list as a patch leaves it, before the server has answered. `deployed`: something runs with
 * what the list held, so that a change waits for a deploy.
 */
export function patched(list: VariableList, patch: VariablesPatch, deployed: boolean): VariableList {
  const variables = new Map(list.variables.map((v) => [v.key, v]))
  const resolved = { ...list.resolved }
  const changes = { ...list.changes }
  const unreadable = new Set(list.unreadable)
  const changed = (key: string, change: VariableChange['change']) => {
    if (deployed) changes[key] = { key, change }
  }
  for (const key of patch.remove ?? []) {
    if (!variables.delete(key)) continue
    delete resolved[key]
    unreadable.delete(key)
    if (changes[key]?.change === 'added') delete changes[key]
    else changed(key, 'removed')
  }
  for (const [key, value] of Object.entries(patch.set ?? {})) {
    const old = variables.get(key)
    if (!old) changed(key, changes[key] ? 'edited' : 'added')
    else if (changes[key]?.change !== 'added') changed(key, 'edited')
    variables.set(key, { id: key, serviceId: null, environmentId: '', updatedAt: '', ...old, key, value: old?.sealed ? '' : value })
    // What a reference leads to is the server's to say.
    if (leads(value) || old?.sealed) delete resolved[key]
    else resolved[key] = value
    if (!old?.sealed) unreadable.delete(key)
  }
  for (const key of patch.seal ?? []) {
    const old = variables.get(key)
    if (!old) continue
    variables.set(key, { ...old, value: '', sealed: true })
    delete resolved[key]
    unreadable.add(key)
  }
  return { ...list, variables: [...variables.values()].sort(byName), resolved, changes, unreadable: [...unreadable] }
}

/** The variables a patch is about. */
export const touched = (p: VariablesPatch) => [...Object.keys(p.set ?? {}), ...(p.remove ?? []), ...(p.seal ?? [])]

export interface Edit {
  patch: VariablesPatch
  /** What it does to each variable it is about, as of when it was made. */
  did: VariableList['changes']
}

export function editOf(list: VariableList, patch: VariablesPatch, deployed: boolean): Edit {
  const { changes } = patched(list, patch, deployed)
  return { patch, did: Object.fromEntries(touched(patch).flatMap((key) => (changes[key] ? [[key, changes[key]]] : []))) }
}

/**
 * A list with edits on top. The server answers in two halves, what there is and what was changed, and
 * either may come first; so what an edit did is not worked out again from a list that has it already.
 */
export const onTop = (list: VariableList, edits: Edit[], deployed: boolean) =>
  edits.reduce((l, { patch, did }) => {
    const { changes, ...next } = patched(l, patch, deployed)
    for (const key of touched(patch)) delete changes[key]
    return { ...next, changes: { ...changes, ...did } }
  }, list)

/**
 * What puts a patch back, from what the list held before it; null when that is not known, because a
 * sealed value was replaced or deleted.
 */
export function inverse(list: VariableList, patch: VariablesPatch): VariablesPatch | null {
  const set: Record<string, string> = {}
  const remove: string[] = []
  for (const key of [...Object.keys(patch.set ?? {}), ...(patch.remove ?? [])]) {
    const old = list.variables.find((v) => v.key === key)
    if (old?.sealed) return null
    if (old) set[key] = old.value
    else if (patch.set?.[key] !== undefined) remove.push(key)
  }
  return { set, remove }
}

/**
 * Another name for a variable: the new one with its value, the old one gone, and in the same list
 * whatever led to the old name leads to the new one.
 */
export function renamed(list: VariableList, from: string, to: string, refs: References | undefined, selfId?: string): VariablesPatch {
  const own = refs?.services.find((s) => s.id === selfId)
  const here = (scope: string) => (selfId ? !scope || (!!own && !!refs && scopeService(refs, scope) === own) : scope.toLowerCase() === 'shared')
  const set: Record<string, string> = {}
  for (const v of list.variables) {
    if (v.sealed) continue
    const value = splitReferences(v.value)
      .map((p) => (p.ref?.key === from && here(p.ref.scope) ? `\${{${refPath({ scope: p.ref.scope, key: to })}}}` : p.text))
      .join('')
    if (v.key === from) set[to] = value
    else if (value !== v.value) set[v.key] = value
  }
  return { set, remove: [from] }
}

/** The values that differ from the list's. A sealed one always does: nobody can compare it. */
export function news(list: VariableList, values: Record<string, string>): Record<string, string> {
  const held = new Map(list.variables.map((v) => [v.key, v]))
  return Object.fromEntries(
    Object.entries(values).filter(([key, value]) => {
      const old = held.get(key)
      return !old || !!old.sealed || old.value !== value
    }),
  )
}

export interface Counts {
  added: number
  updated: number
  deleted: number
}

export function counts(list: VariableList, patch: VariablesPatch): Counts {
  const held = new Set(list.variables.map((v) => v.key))
  const set = Object.keys(patch.set ?? {})
  const updated = set.filter((k) => held.has(k)).length
  return { added: set.length - updated, updated, deleted: patch.remove?.length ?? 0 }
}

/** What was done, in words: "5 variables added", "5 added, 2 updated". */
export function said({ added, updated, deleted }: Counts): string {
  const parts = [
    [added, 'added'],
    [updated, 'updated'],
    [deleted, 'deleted'],
  ].filter(([n]) => n !== 0) as Array<[number, string]>
  if (parts.length === 0) return 'Nothing changed'
  if (parts.length === 1) return `${pluralize(parts[0][0], 'variable')} ${parts[0][1]}`
  return parts.map(([n, what]) => `${n} ${what}`).join(', ')
}

/** The lines of a paste that are not among the variables, in words. */
export function leftOut(errors: ParsedEnv['errors']): string | undefined {
  if (errors.length === 0) return undefined
  if (errors.length === 1) return `Line ${errors[0].line} was left out: ${errors[0].why}`
  if (errors.length > 4) return `${errors.length} lines were left out`
  const lines = errors.map((e) => e.line)
  return `Lines ${lines.slice(0, -1).join(', ')} and ${lines.at(-1)} were left out`
}

// ---- the rows -----------------------------------------------------------------------------------

export interface ListRow {
  key: string
  v?: Variable
  /** It is deleted here, and still in what runs. */
  gone?: VariableChange
}

/** The variables by name, with the deleted ones among them where they can be put back. */
export function rowsOf(list: VariableList, withDeleted: boolean): ListRow[] {
  const rows: ListRow[] = list.variables.map((v) => ({ key: v.key, v }))
  if (withDeleted) {
    const held = new Set(rows.map((r) => r.key))
    for (const c of Object.values(list.changes)) if (c.change === 'removed' && !held.has(c.key)) rows.push({ key: c.key, gone: c })
  }
  return rows.sort(byName)
}

/** Whether a name is looked for: "api key" finds API_KEY. */
export const named = (name: string, looked: string) => name.toLowerCase().includes(asName(looked.trim()).toLowerCase())

/** Whether a row is looked for: by its name, or by what it leads to. A hidden value is never searched. */
export const found = ({ key, v }: ListRow, looked: string) =>
  named(key, looked) || (!!v && !v.sealed && leads(v.value) && v.value.toLowerCase().includes(looked.trim().toLowerCase()))

// ---- as text ------------------------------------------------------------------------------------

/** The line that stands for a sealed variable: its name, since nobody can read its value. */
const sealedLine = (key: string) => `# ${key} is sealed`

/** The list as .env text to edit, by name; a sealed one is a comment in its place. */
export function asText(list: VariableList): string {
  return [...list.variables]
    .sort(byName)
    .map((v) => (v.sealed ? sealedLine(v.key) : toDotenv({ [v.key]: v.value })))
    .join('\n')
}

/** What the edited text changes: a line that is gone deletes its variable, except a sealed one. */
export function fromText(list: VariableList, text: string): { patch: VariablesPatch; errors: ParsedEnv['errors'] } {
  const { values, errors } = parseDotenv(text)
  const remove = list.variables.filter((v) => !v.sealed && !(v.key in values)).map((v) => v.key)
  return { patch: { set: news(list, values), ...(remove.length > 0 && { remove }) }, errors }
}

/** The values as the app gets them, as .env text, and how many are sealed and left out. */
export function toCopy(list: VariableList): { text: string; count: number; left: number } {
  const readable = list.variables.filter((v) => !list.unreadable.includes(v.key) && !v.sealed)
  return {
    text: toDotenv(Object.fromEntries(readable.map((v) => [v.key, list.resolved[v.key] ?? v.value]))),
    count: readable.length,
    left: list.variables.length - readable.length,
  }
}

// ---- what is wrong ------------------------------------------------------------------------------

export interface Problem {
  text: string
  /** The reference it most likely meant, and the value with it. */
  fix?: { path: string; value: string }
  /** Where the reference stands in the value, to choose another in its place. */
  at?: [number, number]
  /** The service it leads to was deleted: with that put back, nothing is wrong. */
  gone?: Gone
}

type Gone = Pick<Deleted, 'id' | 'name'>

type Warning = { kind: 'service' | 'variable' | 'circle'; scope: string; key: string } | { kind: 'deep' }

/** The server's warnings (internal/server/vars.go envResolver), read back. */
function readWarning(w: string): Warning | null {
  let m = /^reference to unknown service "(.*)"$/.exec(w)
  if (m) return { kind: 'service', scope: m[1].replace(/\\(["\\])/g, '$1'), key: '' }
  m = /^(?:reference to unknown variable|(circular) variable reference:) (.*)\.([^.]+)$/.exec(w)
  if (m) return { kind: m[1] ? 'circle' : 'variable', scope: m[2], key: m[3] }
  return w === 'variable references nested too deeply' ? { kind: 'deep' } : null
}

/** A broken reference in words. */
function brokenText(refs: References, r: Reference, what: 'service' | 'variable'): string {
  if (what === 'service') return `No service is called ${r.scope}`
  if (!r.scope) return `No variable is called ${r.key}`
  if (r.scope.toLowerCase() === 'shared') return `No shared variable is called ${r.key}`
  return `${scopeService(refs, r.scope)?.name ?? r.scope} has no variable called ${r.key}`
}

/**
 * What is wrong with each variable, by name, with what mends it; and what the server says about none
 * of them in particular: a reference that is broken further on, or in a sealed value.
 */
export function problems(list: VariableList, refs: References, selfId?: string, deleted: Gone[] = []): { rows: Record<string, Problem>; rest: string[] } {
  const rows: Record<string, Problem> = {}
  const self = refs.services.find((s) => s.id === selfId)
  // The server has them in no order, another one each time.
  const warnings = list.warnings && [...list.warnings].sort().map((w) => ({ w, read: readWarning(w) }))
  const told = new Set<string>()
  /** Whether the server says so too: names here may be a moment older than its answer. */
  const confirmed = (r: Reference, what: 'service' | 'variable') => {
    if (!warnings) return true
    const scope = r.scope || self?.slug || ''
    const same = warnings.filter(({ read }) => read?.kind === what && read.scope === scope && (what === 'service' || read.key === r.key))
    same.forEach(({ w }) => told.add(w))
    return same.length > 0
  }
  for (const v of list.variables) {
    if (v.sealed) continue
    for (const part of splitReferences(v.value)) {
      if (!part.ref) continue
      const [start, end] = [part.at, part.at + part.text.length]
      const what = missing(refs, selfId, part.ref)
      if (!what || !confirmed(part.ref, what) || rows[v.key]) continue
      const gone = what === 'service' && goneOf(deleted, part.ref.scope)
      if (gone) {
        // Never another service in its place: that one's database may be another app's.
        rows[v.key] = { text: goneText(gone), gone, at: [start, end] }
        continue
      }
      const path = repair(refs, referenceCandidates(refs, selfId, v.key), part.ref)
      rows[v.key] = {
        text: brokenText(refs, part.ref, what),
        at: [start, end],
        ...(path && { fix: { path, value: `${v.value.slice(0, start)}\${{${path}}}${v.value.slice(end)}` } }),
      }
    }
  }
  const rest: string[] = []
  for (const { w, read } of warnings ?? []) {
    if (told.has(w)) continue
    if (read?.kind === 'circle') {
      const circle = read
      const of = circle.scope.toLowerCase() === 'shared' ? undefined : scopeService(refs, circle.scope)
      const here = list.variables.find((v) => (of && of === self ? v.key === circle.key : splitReferences(v.value).some((p) => p.ref && refPath(p.ref) === `${circle.scope}.${circle.key}`)))
      if (here && !rows[here.key]) {
        const refsHere = splitReferences(here.value).filter((p) => p.ref)
        rows[here.key] = {
          text: of === self ? 'It leads back to itself' : `${circle.scope}.${circle.key} leads back to itself`,
          ...(refsHere.length === 1 && { at: [refsHere[0].at, refsHere[0].at + refsHere[0].text.length] }),
        }
        continue
      }
      if (here) continue
    }
    const line = restText(read, w, deleted)
    if (!rest.includes(line)) rest.push(line)
  }
  return { rows, rest }
}

/** The deleted service a reference calls by its name. */
const goneOf = (deleted: Gone[], scope: string) => deleted.find((d) => alike(d.name, scope) === 1)

const goneText = (d: Gone) => `${d.name} was deleted`

function restText(read: Warning | null, w: string, deleted: Gone[]): string {
  if (!read) return w
  const gone = read.kind === 'service' && goneOf(deleted, read.scope)
  if (gone) return goneText(gone)
  switch (read.kind) {
    case 'service':
      return `A value leads to a service called ${read.scope}, which does not exist`
    case 'variable':
      return `A value leads to ${read.scope}.${read.key}, which does not exist`
    case 'circle':
      return `${read.scope}.${read.key} leads back to itself`
    case 'deep':
      return 'A value leads on through more than ten references'
  }
}

// ---- a value in the open ------------------------------------------------------------------------

/** A value with its secret hidden: a URL's password, or all but its first few characters. */
export function hushed(value: string): string {
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) return value.replace(/(:\/\/[^:/@]*:).*@/s, '$1•••@')
  return value.length > 6 ? `${value.slice(0, 4)}•••` : '•••'
}

const DOTS = '••••'

/**
 * What stands beside a reference, with all of it that could be a secret behind dots: the scheme of an
 * address and what only separates give nothing away.
 */
export function veiled(text: string): string {
  const scheme = /^[a-z][a-z0-9+.:-]*:\/\//i.exec(text)?.[0] ?? ''
  const rest = text.slice(scheme.length)
  return scheme + (/[\p{L}\p{N}]/u.test(rest) ? DOTS : rest)
}

/** What a person hears where another sees dots, a mark or a lock. */
export function spoken(v: Variable, shown: boolean): string {
  if (v.sealed) return 'sealed'
  if (v.value === '') return 'empty'
  const parts = splitReferences(v.value)
  if (parts.some((p) => p.ref)) return parts.map((p) => (p.ref ? refPath(p.ref) : shown ? p.text : veiled(p.text).replace(DOTS, ' hidden').trim())).join(' ')
  return shown ? v.value : 'hidden'
}

/** The name being typed as it can be: what stands between words becomes "_". */
export const asName = (typed: string) => typed.replace(/[\s-]+/g, '_')

const MAX_VALUE = 64 * 1024

/** Why a variable cannot be saved like this; null when it can. The server's own rules (vars.go). */
export function refusal(name: string, value: string): string | null {
  if (!name) return 'It needs a name'
  if (!/^[A-Za-z_]/.test(name)) return 'A name starts with a letter'
  if (!/^[A-Za-z0-9_]+$/.test(name)) return 'A name has only letters, digits and _'
  if (name.length > 256) return 'The name is longer than 256 characters'
  if (value.length > MAX_VALUE || new TextEncoder().encode(value).length > MAX_VALUE) return 'The value is larger than 64 KB'
  return null
}

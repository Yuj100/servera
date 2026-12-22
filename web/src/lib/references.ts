/**
 * Variable references (${{KEY}}, ${{shared.KEY}}, ${{Service.KEY}}): what a value can use, the one
 * being typed at the caret, a match that ranks them the way people type ("pgs" finds Postgres,
 * "pgurl" Postgres.DATABASE_URL), and what to write instead of one that leads nowhere. Pure
 * functions, no React.
 */

import type { ReferenceScope, References } from './types'

/** The server's syntax (internal/server/vars.go refRe). */
export const REF_PATTERN = /\$\{\{\s*(?:([^{}]+?)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g

export interface Reference {
  /** The service it names, "shared", or nothing for the service the value belongs to. */
  scope: string
  key: string
}

/** What a reference says between its braces: Postgres.DATABASE_URL. */
export const refPath = (r: Reference) => (r.scope ? `${r.scope}.${r.key}` : r.key)

/** The name in a scope, without the quotes Railway puts around one with dots or spaces (vars.go refScope). */
function scopeName(raw: string): string {
  const s = raw.trim()
  const quoted = s.length >= 2 && (s[0] === '"' || s[0] === "'") && s.at(-1) === s[0]
  return quoted ? s.slice(1, -1).trim() : s
}

/** A piece of a value: text, or a reference as it is written. */
export interface Part {
  text: string
  /** Where in the value it starts. */
  at: number
  ref?: Reference
}

/** A value in the order it is written: its text, and the references in it. */
export function splitReferences(value: string): Part[] {
  const out: Part[] = []
  let last = 0
  for (const m of value.matchAll(REF_PATTERN)) {
    if (m.index > last) out.push({ text: value.slice(last, m.index), at: last })
    out.push({ text: m[0], at: m.index, ref: { scope: scopeName(m[1] ?? ''), key: m[2] } })
    last = m.index + m[0].length
  }
  if (last < value.length) out.push({ text: value.slice(last), at: last })
  return out
}

/** The one reference a value is, when it is that and nothing else. */
export function wholeReference(value: string): Reference | null {
  const parts = splitReferences(value.trim())
  return parts.length === 1 ? (parts[0].ref ?? null) : null
}

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()
const isShared = (scope: string) => same(scope, 'shared')

/** The service a scope names, by its name or its slug in any case, as the server looks it up. */
export function scopeService(refs: References, scope: string): ReferenceScope | undefined {
  return refs.services.find((s) => same(s.name, scope)) ?? refs.services.find((s) => same(s.slug, scope))
}

/**
 * What can be referenced, with the names a list holds right now: the server's answer is a moment
 * older than an edit. `selfId` is the service the list belongs to, none for the shared variables.
 */
export function withNames(refs: References, selfId: string | undefined, names: string[]): References {
  if (!selfId) return { ...refs, shared: names }
  return { ...refs, services: refs.services.map((s) => (s.id === selfId ? { ...s, own: names, provided: s.provided.filter((k) => !names.includes(k)) } : s)) }
}

/** What a reference names that does not exist here: a service, a variable, or nothing (it leads somewhere). */
export function missing(refs: References, selfId: string | undefined, r: Reference): 'service' | 'variable' | null {
  if (isShared(r.scope)) return refs.shared.includes(r.key) ? null : 'variable'
  const service = r.scope ? scopeService(refs, r.scope) : refs.services.find((s) => s.id === selfId)
  // In a shared value a name alone belongs to whichever service uses it, so nobody can say here.
  if (!service) return r.scope ? 'service' : null
  return service.own.includes(r.key) || service.provided.includes(r.key) ? null : 'variable'
}

export type CandidateKind = 'own' | 'provided' | 'shared' | 'service'

export interface Candidate {
  /** What goes between ${{ and }}: KEY, shared.KEY or Service.KEY. */
  path: string
  kind: CandidateKind
  key: string
  /** The service a 'service' candidate belongs to. */
  serviceId?: string
  rank: number
}

/** Servera's own facts about a service. What else it provides lets someone in: a pooler's address, a bucket's keys. */
export const isFact = (name: string) => /^(SERVERA|RAILWAY)_/.test(name)

/**
 * What is offered first while nothing typed says more: what values are most often led to. Servera's
 * facts come last, except the private name others reach an app by.
 */
const RANK = { databaseAddress: 0, reachedBy: 1, shared: 2, ofAnother: 3, own: 4, fact: 5 }

/**
 * The references a value can use: for a service's own value, its variables as ${{KEY}}; the shared
 * ones; and every other service's, by name (as Railway writes them) unless the name cannot be
 * written in a reference or is not unique, then by slug. `except` is the variable being written: it
 * cannot lead to itself.
 */
export function referenceCandidates(refs: References, selfId?: string, except?: string): Candidate[] {
  const out: Candidate[] = []
  const self = refs.services.find((s) => s.id === selfId)
  if (self) {
    for (const key of self.own) if (key !== except) out.push({ path: key, kind: 'own', key, rank: RANK.own })
    for (const key of self.provided) if (key !== except) out.push({ path: key, kind: 'provided', key, rank: RANK.fact })
  }
  for (const key of refs.shared) if (self || key !== except) out.push({ path: `shared.${key}`, kind: 'shared', key, rank: RANK.shared })
  const names = new Map<string, number>()
  for (const s of refs.services) names.set(s.name.toLowerCase(), (names.get(s.name.toLowerCase()) ?? 0) + 1)
  for (const s of refs.services) {
    if (s.id === selfId) continue
    const writable = /^[^{}.'"]+$/.test(s.name) && names.get(s.name.toLowerCase()) === 1 && !isShared(s.name)
    const scope = writable ? s.name : s.slug
    const address = s.kind === 'database' ? s.own.find((k) => k.endsWith('_URL') && !k.includes('PUBLIC')) : undefined
    const add = (key: string, rank: number) => out.push({ path: `${scope}.${key}`, kind: 'service', key, serviceId: s.id, rank })
    for (const key of s.own) add(key, key === address ? RANK.databaseAddress : RANK.ofAnother)
    const reachedBy = (key: string) => !isFact(key) || (key === 'SERVERA_PRIVATE_DOMAIN' && !address && s.kind !== 'bucket')
    for (const key of s.provided) add(key, reachedBy(key) ? RANK.reachedBy : RANK.fact)
  }
  return out
}

/**
 * The reference being typed at the caret: where it stands, and what was typed of it so far as the
 * query. After "${{" that is anything a service may be called; after a "$" alone it ends with the
 * word, and a "$" inside a word ("pa$sword") starts none. null when the caret is not in one.
 */
export function referenceAtCaret(text: string, caret: number): { start: number; end: number; query: string } | null {
  const before = text.slice(0, caret)
  const open = /\$\{(?:\{\s*([^{}\n]*))?$/.exec(before)
  if (open) {
    // The rest of one that was whole already, or the braces typed before, go with it.
    const rest = /^[^{}\n]*\}\}/.exec(text.slice(caret))
    return { start: open.index, end: caret + (rest ? rest[0].length : 0), query: open[1] ?? '' }
  }
  const bare = /(^|[^A-Za-z0-9$])\$([A-Za-z0-9_.-]*)$/.exec(before)
  return bare ? { start: bare.index + bare[1].length, end: caret, query: bare[2] } : null
}

/** Writes ${{path}} in place of what stands from start to end; returns the text and the new caret. */
export function insertReference(text: string, start: number, end: number, path: string): { text: string; caret: number } {
  const ref = `\${{${path}}}`
  return { text: text.slice(0, start) + ref + text.slice(end), caret: start + ref.length }
}

export interface Match {
  candidate: Candidate
  score: number
  /** Indices in candidate.path the query matched, to show why it is there. */
  hits: number[]
}

const boundary = (s: string, i: number) => i === 0 || s[i - 1] === '.' || s[i - 1] === '_' || (/[a-z]/.test(s[i - 1]) && /[A-Z]/.test(s[i]))

/**
 * A fuzzy match of query against path: every query character in order, case-insensitive. Matches
 * at the start of a word (after ".", "_" or a case change) and runs of consecutive characters score
 * higher, so "pgs" ranks Postgres.* first and "dburl" finds DATABASE_URL. null when it does not match.
 */
export function fuzzyMatch(query: string, path: string): { score: number; hits: number[] } | null {
  if (!query) return { score: 0, hits: [] }
  const q = query.toLowerCase()
  const p = path.toLowerCase()
  // Best of a greedy pass from every place the first character occurs.
  let best: { score: number; hits: number[] } | null = null
  for (let from = p.indexOf(q[0]); from >= 0; from = p.indexOf(q[0], from + 1)) {
    const hits: number[] = []
    let i = from
    for (const ch of q) {
      // Prefer the next word start that matches, else the next character.
      let at = -1
      for (let j = i; j < p.length; j++) {
        if (p[j] === ch && (boundary(path, j) || (hits.length > 0 && j === hits[hits.length - 1] + 1))) {
          at = j
          break
        }
      }
      if (at < 0) at = p.indexOf(ch, i)
      if (at < 0) {
        hits.length = 0
        break
      }
      hits.push(at)
      i = at + 1
    }
    if (hits.length !== q.length) continue
    let score = 0
    hits.forEach((h, n) => {
      score += 1
      if (boundary(path, h)) score += 8
      if (n > 0 && h === hits[n - 1] + 1) score += 5
    })
    score -= hits[0] * 0.5 // earlier is better
    score -= (path.length - q.length) * 0.05 // shorter is better
    if (p.startsWith(q)) score += 20
    if (!best || score > best.score) best = { score, hits }
  }
  return best
}

const flat = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '')
const words = (s: string) => s.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean)

/**
 * How well a candidate suits the variable being written, by name alone: DATABASE_URL most likely
 * wants another DATABASE_URL, PG_HOST a PGHOST, API_URL something of the service api and
 * AWS_ACCESS_KEY_ID a bucket's ACCESS_KEY_ID. 0: nothing says so.
 */
export function suits(name: string, c: Candidate): number {
  const want = flat(name)
  if (!want) return 0
  if (flat(c.key) === want) return 10
  const scope = flat(c.path.slice(0, -c.key.length))
  const [key, asked] = [flat(c.key), words(name)]
  const inKey = asked.filter((w) => w.length > 1 && key.includes(w))
  const inScope = asked.filter((w) => w.length > 1 && scope !== 'shared' && scope.includes(w))
  // One word in common ("URL") says little; together with the service, or all of them, it does.
  if (inKey.length + inScope.length >= asked.length) return 6
  if (inScope.length > 0) return 3 + inKey.length
  return name.toUpperCase().endsWith(`_${c.key.toUpperCase()}`) ? 2 : 0
}

/**
 * The candidates that match query, best first; among equals the ones that suit the variable `name`,
 * then by rank. A query that names a service ("pgs" for Postgres) matches all its variables alike; one
 * with a "." or one that names no service matches the whole path.
 */
export function rankCandidates(query: string, candidates: Candidate[], name = ''): Match[] {
  const out: Array<Match & { fit: number }> = []
  for (const c of candidates) {
    const dot = c.path.length - c.key.length - 1
    const scoped = dot > 0 && !query.includes('.') ? fuzzyMatch(query, c.path.slice(0, dot)) : null
    const m = scoped && query ? { score: scoped.score + 30, hits: scoped.hits } : fuzzyMatch(query, c.path)
    if (m) out.push({ candidate: c, score: m.score, hits: m.hits, fit: suits(name, c) })
  }
  return out.sort(
    (a, b) =>
      b.score - a.score ||
      b.fit - a.fit ||
      a.candidate.rank - b.candidate.rank ||
      a.candidate.path.localeCompare(b.candidate.path),
  )
}

/** How alike two names are, 0 to 1: the share of letter pairs they have in common. */
export function alike(a: string, b: string): number {
  const [x, y] = [flat(a), flat(b)]
  if (!x || !y) return 0
  if (x === y) return 1
  const pairs = (s: string) => Array.from({ length: s.length - 1 }, (_, i) => s.slice(i, i + 2))
  const rest = pairs(y)
  const total = x.length - 1 + rest.length
  let shared = 0
  for (const p of pairs(x)) {
    const i = rest.indexOf(p)
    if (i >= 0) {
      rest.splice(i, 1)
      shared++
    }
  }
  return total > 0 ? (2 * shared) / total : 0
}

/** Below this two names are different things, not one of them misspelt. */
const ALIKE = 0.6

/**
 * What a reference that leads nowhere most likely meant: the same variable of a service whose name
 * is close, or of the only one that has it; else the variable of that name nearest to it. null when
 * nothing is near enough to offer.
 */
export function repair(refs: References, candidates: Candidate[], r: Reference): string | null {
  const best = (list: Candidate[], score: (c: Candidate) => number) =>
    list.map((c) => ({ c, n: score(c) })).sort((a, b) => b.n - a.n || a.c.path.localeCompare(b.c.path))[0]
  const of = (c: Candidate) => refs.services.find((s) => s.id === c.serviceId)
  const service = r.scope && !isShared(r.scope) ? scopeService(refs, r.scope) : undefined
  if (r.scope && !isShared(r.scope) && !service) {
    const has = candidates.filter((c) => c.kind === 'service' && c.key === r.key)
    const near = best(has, (c) => Math.max(alike(of(c)!.name, r.scope), alike(of(c)!.slug, r.scope), alike(of(c)!.template, r.scope)))
    return near && (near.n >= ALIKE || has.length === 1) ? near.c.path : null
  }
  const kin = candidates.filter((c) => (service ? c.serviceId === service.id : r.scope ? c.kind === 'shared' : c.kind !== 'service'))
  const near = best(kin, (c) => alike(c.key, r.key))
  return near && near.n >= ALIKE ? near.c.path : null
}

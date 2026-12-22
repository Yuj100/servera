import type { DomainsState } from '@/lib/types'

export type DomainMove = NonNullable<DomainsState['move']>
type Check = NonNullable<DomainMove['checks']>[number]

/** The names under a domain a person types: the dashboard at servera.<it>, services under apps.<it>. */
export function namesUnder(domain: string): { panel: string; base: string } {
  const d = domain
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/[/:?#].*$/, '')
    .replace(/^\*?\./, '')
    .replace(/\.$/, '')
  return d ? { panel: `servera.${d}`, base: `apps.${d}` } : { panel: '', base: '' }
}

/** A name as it is typed or pasted: "https://Servera.Acme.dev/" and "*.apps.acme.dev" are names too. */
export function asName(typed: string): string {
  return typed
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/[/:?#].*$/, '')
    .replace(/^\*\./, '')
}

/** The domain that names are managed under: "acme.dev" for servera.acme.dev and apps.acme.dev. */
export function sharedDomain(names: string[]): string | null {
  const [first, ...rest] = names.map((n) => n.replace(/^\*\./, '').split('.').reverse())
  if (!first) return null
  let n = 0
  while (n < first.length && rest.every((r) => r[n] === first[n])) n++
  // One name alone is managed one step up: its own record is made there.
  if (rest.length === 0) n = Math.max(2, first.length - 1)
  return n >= 2 ? first.slice(0, n).reverse().join('.') : null
}

export interface Standing {
  /** ok: it is ready. waiting: it comes by itself. wrong: something has to be changed. */
  is: 'ok' | 'waiting' | 'wrong'
  /** In a few words, beside the name. */
  says: string
  /** What to do about it. */
  fix?: string
}

/** How one new name stands, from what the server found when it asked it (probeDetail in domains.go). */
export function standing(check: Check | undefined): Standing {
  if (check?.ok) return { is: 'ok', says: 'Ready' }
  const found = check?.detail.replace(check.host, '').trim() ?? ''
  if (!found || found === 'Checking…') return { is: 'waiting', says: 'Looking…' }
  if (found.startsWith('does not resolve')) return { is: 'waiting', says: 'No record yet' }
  if (found.startsWith('points here')) return { is: 'waiting', says: 'Waiting for certificate' }
  if (found.startsWith('does not answer')) return { is: 'wrong', says: 'Does not answer', fix: 'Compare the record, and check that a firewall leaves ports 80 and 443 open.' }
  if (found.startsWith('answers')) return { is: 'wrong', says: 'Points elsewhere', fix: 'Another server answers there. Change the record to the value above.' }
  const text = found.replace(/^:\s*/, '')
  return { is: 'wrong', says: 'Could not be checked', fix: text.charAt(0).toUpperCase() + text.slice(1) }
}

export interface NewName {
  name: string
  records: Array<{ type: string; value: string }>
  check: Check | undefined
}

/**
 * The names a move brings, each with the records it needs and how it stands. A name that stays has
 * its records already; it is listed only when it stopped answering, because the move waits for it.
 */
export function newNames(d: DomainsState): NewName[] {
  const m = d.move
  if (!m) return []
  const records = (name: string) => (m.records ?? []).filter((r) => r.name === name).map(({ type, value }) => ({ type, value }))
  const checks = m.checks ?? []
  const panel = checks.find((c) => c.host === m.panel)
  const base = checks.find((c) => c.host !== m.panel && c.host.endsWith(`.${m.base}`))
  const out: NewName[] = []
  if (m.panel !== d.panel) out.push({ name: m.panel, records: records(m.panel), check: panel })
  else if (panel && standing(panel).is === 'wrong') out.push({ name: m.panel, records: [], check: panel })
  if (m.base !== d.base) out.push({ name: `*.${m.base}`, records: records(`*.${m.base}`), check: base })
  return out
}

/**
 * The installer asked for the move: it goes by itself once the names are ready, unless sign-in
 * providers must learn the new address first.
 */
export const movesByItself = (d: DomainsState) => d.move?.origin === 'env' && (d.move.panel === d.panel || d.signInProviders === 0)

/** What the row of an address that is about to change says under it. */
export function moveNote(d: DomainsState, which: 'panel' | 'base'): { text: string; tone: 'warning' | 'danger' } | null {
  const m = d.move
  if (!m || m[which] === d[which]) return null
  const name = which === 'panel' ? m.panel : `*.${m.base}`
  // One reason for both: it stands under the first of them.
  if (movesByItself(d) && m.error) return { text: `Could not move to ${name}${which === 'base' && m.panel !== d.panel ? '' : `: ${m.error}`}`, tone: 'danger' }
  if (m.proven && !movesByItself(d)) return { text: `Ready to move to ${name}`, tone: 'warning' }
  const s = standing(newNames(d).find((n) => n.name === name)?.check)
  const why = { 'No record yet': 'no DNS record yet', 'Waiting for certificate': 'waiting for its certificate', 'Points elsewhere': 'it points elsewhere', 'Does not answer': 'it does not answer', 'Could not be checked': 'it could not be checked' }[s.says]
  return { text: `Moving to ${name}${why ? `: ${why}` : ''}`, tone: 'warning' }
}

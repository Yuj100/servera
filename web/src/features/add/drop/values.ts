import type { Packed } from '@/lib/pack'
import type { Choices, Planned, Variable } from './plans'

/** Where one of the folder's databases is: a new one, one the project has, or where its .env says. */
export interface Where {
  id: string
  name: string
}
export const NEW = 'new'
export const OWN = 'own'

export interface Asked {
  /** What only a person knows, in the order the folder names it. */
  fields: Variable[]
  /** What was found in the folder's own .env, by name. */
  own: Variable[]
  /** What the app starts without. */
  optional: Variable[]
}

/** The value a variable has in the folder's own .env: the app's folder first, then the ones around it. */
export function ownValue(v: Variable, planned: Planned, env: Packed['env']): string | undefined {
  const dirs = v.apps.map((name) => planned.plan.apps.find((a) => a.name === name)?.dir ?? '')
  for (let dir of dirs.length ? dirs : ['']) {
    for (;;) {
      const value = env[dir]?.[v.name]
      if (value) return value
      if (!dir) break
      dir = dir.includes('/') ? dir.slice(0, dir.lastIndexOf('/')) : ''
    }
  }
  return undefined
}

/** Which values a person sees: with an update, only what is new since. */
export function asked(planned: Planned, env: Packed['env'], update: boolean): Asked {
  const news = update ? (planned.update?.ask ?? []) : undefined
  const out: Asked = { fields: [], own: [], optional: [] }
  for (const v of planned.plan.variables) {
    if (news && !news.includes(v.name)) continue
    if (v.from === 'database' || v.from === 'secret') continue // they follow the database that is chosen
    if (v.own && ownValue(v, planned, env) !== undefined) out.own.push(v)
    else if (v.from !== 'person') continue
    else if (v.optional) out.optional.push(v)
    else out.fields.push(v)
  }
  return out
}

/** Where each database may be; the first is where it is unless somebody chooses. */
export function places(planned: Planned, env: Packed['env']): Array<{ kind: string; name: string; among: Where[] }> {
  return planned.plan.databases.map(({ kind, name, elsewhere }) => {
    const there = planned.databases.filter((d) => d.kind === kind).map((d) => ({ id: d.serviceId, name: d.name }))
    const own = elsewhere && planned.plan.variables.find((v) => v.of === name && v.from === 'database' && v.own && ownValue(v, planned, env))
    return { kind, name, among: [...(own ? [{ id: OWN, name: hostOf(ownValue(own, planned, env)!) }] : []), { id: NEW, name: `A new ${name}` }, ...there] }
  })
}

/** The server a database's address names; what is not an address is only called by where it is from. */
function hostOf(address: string): string {
  const host = /^[a-z][a-z0-9+.-]*:\/\/(?:[^/@\s]*@)?([^/:?#\s]+)/i.exec(address)?.[1]
  return host ?? 'The one in your .env'
}

/** What Deploy sends: every value that was given, and by name what stays empty on purpose. */
export function choices(planned: Planned, env: Packed['env'], given: { values: Record<string, string>; start: Record<string, string>; databases: Record<string, string> }, update: boolean): Choices {
  const { fields, own } = asked(planned, env, update)
  const answers: Record<string, string> = {}
  for (const v of own) answers[v.name] = ownValue(v, planned, env)!
  for (const [name, value] of Object.entries(given.values)) {
    if (value.trim()) answers[name] = value
    else delete answers[name]
  }
  const databases: Record<string, string> = {}
  if (!update) {
    for (const { kind, name, among } of places(planned, env)) {
      const at = given.databases[kind] ?? among[0].id
      if (at !== OWN) databases[kind] = at
      // With it go the secrets that what is in it was written with.
      else for (const v of planned.plan.variables) if (v.of === name && v.own) answers[v.name] = ownValue(v, planned, env) ?? ''
    }
  }
  return { answers, databases, start: given.start, without: [...fields, ...own].map((v) => v.name).filter((name) => !answers[name]?.trim()), update }
}

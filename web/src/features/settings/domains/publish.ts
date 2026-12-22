import type { PublishState } from '@/lib/types'

/** Where the dialog stands: Cloudflare to connect, the domain to choose, or what is on its way. */
export type PublishStep = 'token' | 'domain' | 'opening'

export function publishStep(st: PublishState): PublishStep {
  if (st.door === 'cloudflare') return 'opening'
  // Without anywhere it can publish at, another token is the only way on.
  if (!st.connected) return 'token'
  if (st.free && !st.free.problem) return 'domain'
  if (st.zones.length === 0 || st.zones.every((z) => z.problem?.includes('token'))) return 'token'
  return 'domain'
}

/** Why the token that is there does not do. */
export function tokenTrouble(st: PublishState): string | undefined {
  if (!st.connected) return undefined
  return st.problem ?? st.free?.problem ?? st.zones[0]?.problem ?? 'The token reaches no domains.'
}

export interface PublishChoice {
  key: string
  name: string
  kind?: string
  account?: string
}

/**
 * Where it can open: at its free name first, once for each Cloudflare account that could carry it, then
 * at the domains of one's own.
 */
export function choices(st: PublishState): PublishChoice[] {
  const accounts = st.free?.problem ? [] : (st.free?.accounts ?? [])
  return [
    ...accounts.map((a) => ({ key: `free ${a.id}`, name: st.free!.name, kind: accounts.length > 1 ? a.name : 'Free', account: a.id })),
    ...st.zones.filter((z) => !z.problem).map((z) => ({ key: z.name, name: z.name })),
  ]
}

/** What opens: the dashboard, then every app, under the domain once it is chosen. */
export function opens(st: PublishState, domain?: string): Array<{ name: string; host: string; teamOnly?: boolean }> {
  const base = domain ?? st.base
  const own = domain && domain !== st.free?.name
  return [
    { name: 'Dashboard', host: own ? `servera.${domain}` : st.panel },
    ...st.addresses.map((a) => ({
      name: a.service,
      host: a.moves && a.hostname.endsWith(`.${st.base}`) ? `${a.hostname.slice(0, -st.base.length)}${base}` : a.hostname,
      teamOnly: a.protected || undefined,
    })),
  ]
}

/** Cloudflare's form for a token with what publishing needs chosen: at the free name, and at a domain. */
export const publishToken = `https://dash.cloudflare.com/profile/api-tokens?permissionGroupKeys=${encodeURIComponent(
  JSON.stringify([
    { key: 'argotunnel', type: 'edit' },
    { key: 'workers_scripts', type: 'edit' },
    { key: 'page', type: 'edit' },
    { key: 'connectivity_directory', type: 'admin' },
    { key: 'account_settings', type: 'read' },
    { key: 'zone', type: 'read' },
    { key: 'dns', type: 'edit' },
  ]),
)}&accountId=*&zoneId=all&name=Servera`

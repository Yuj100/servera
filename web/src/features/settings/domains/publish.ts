import type { PublishState } from '@/lib/types'

/** Where the dialog stands: Cloudflare to connect, the domain to choose, or what is on its way. */
export type PublishStep = 'token' | 'domain' | 'opening'

export function publishStep(st: PublishState): PublishStep {
  if (st.door === 'cloudflare') return 'opening'
  // Without a domain it can publish under, another token is the only way on.
  if (!st.connected || st.zones.length === 0 || st.zones.every((z) => z.problem?.includes('token'))) return 'token'
  return 'domain'
}

/** Why the token that is there does not do. */
export function tokenTrouble(st: PublishState): string | undefined {
  if (!st.connected) return undefined
  return st.problem ?? st.zones[0]?.problem ?? 'The token reaches no domains.'
}

/** What opens: the dashboard, then every app, under the domain once it is chosen. */
export function opens(st: PublishState, domain?: string): Array<{ name: string; host: string; teamOnly?: boolean }> {
  const base = domain ?? st.base
  return [
    { name: 'Dashboard', host: domain ? `servera.${domain}` : st.panel },
    ...st.addresses.map((a) => ({
      name: a.service,
      host: a.moves && a.hostname.endsWith(`.${st.base}`) ? `${a.hostname.slice(0, -st.base.length)}${base}` : a.hostname,
      teamOnly: a.protected || undefined,
    })),
  ]
}

/** Cloudflare's form for a token with what publishing needs chosen. */
export const publishToken = `https://dash.cloudflare.com/profile/api-tokens?permissionGroupKeys=${encodeURIComponent(
  JSON.stringify([
    { key: 'zone', type: 'read' },
    { key: 'dns', type: 'edit' },
    { key: 'argotunnel', type: 'edit' },
  ]),
)}&accountId=*&zoneId=all&name=Servera`

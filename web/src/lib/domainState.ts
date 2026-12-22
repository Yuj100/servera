import type { Domain, DomainDNSState } from './types'
import type { Tone } from './status'

/**
 * A domain's state in words (experience.md, "Domains"): whether it really serves this service,
 * and if not, what is in the way. Only "live" is the good state; "local" is a dev address.
 */
export function domainState(d: Pick<Domain, 'dns'>): { label: string; tone: Tone; busy: boolean } {
  return dnsState(d.dns?.state, d.dns?.provider)
}

/** The same, from a DNS state and the provider it points to. */
export function dnsState(state: DomainDNSState | undefined, provider?: string): { label: string; tone: Tone; busy: boolean } {
  switch (state) {
    case 'live':
      return { label: 'Live', tone: 'success', busy: false }
    case 'local':
      return { label: 'On this computer only', tone: 'neutral', busy: false }
    case 'ready':
      return { label: provider === 'Cloudflare' ? 'Waiting for Cloudflare' : 'Waiting for certificate', tone: 'warning', busy: true }
    case 'proxied':
      return { label: 'Behind Cloudflare proxy', tone: 'warning', busy: false }
    case 'elsewhere':
      return { label: provider ? `Points to ${provider}` : 'Points elsewhere', tone: 'warning', busy: false }
    case 'missing':
      return { label: 'No DNS record', tone: 'warning', busy: false }
    case 'error':
      return { label: 'Check failed', tone: 'danger', busy: false }
    default:
      return { label: 'Checking…', tone: 'neutral', busy: true }
  }
}

/** The name a domain opens under: on a private installation (ADR 0099), its name on that computer. */
export function openHost(d: Pick<Domain, 'hostname' | 'localHostname'>): string {
  return d.localHostname ?? d.hostname
}

/**
 * Where a domain opens. A private installation's local names are on the port its edge has on that
 * computer, which is the dashboard's own when it is opened under .localhost too.
 */
export function domainHref(d: Pick<Domain, 'hostname' | 'localHostname'>): string {
  const host = openHost(d)
  if (!host.endsWith('.localhost')) return `https://${host}`
  const { hostname, port } = window.location
  return `http://${host}${d.localHostname && port && hostname.endsWith('.localhost') ? `:${port}` : ''}`
}

/** What is copied for a domain: its name, or the whole address while only this computer knows it. */
export function domainCopy(d: Pick<Domain, 'hostname' | 'localHostname'>): string {
  return d.localHostname ? domainHref(d) : d.hostname
}

/** Whether requests to the domain reach the service: its DNS points here (or it is a local address). */
function serves(d: Pick<Domain, 'dns'>): boolean {
  const s = d.dns?.state
  return s === 'live' || s === 'local' || s === 'proxied'
}

/**
 * A service's domains in the order to show them: custom domains that work, then generated ones that
 * work, then custom domains still waiting for their DNS, then the rest; the order they were added
 * otherwise. The first is the service's address on its card and in its panel.
 */
export function orderDomains<D extends Pick<Domain, 'kind' | 'dns'>>(domains: D[]): D[] {
  const rank = (d: D) => (d.kind === 'custom' ? 0 : 1) + (serves(d) ? 0 : 2)
  return domains.map((d, i) => ({ d, i })).sort((a, b) => rank(a.d) - rank(b.d) || a.i - b.i).map((x) => x.d)
}

/** The address to show and open for a service: the first domain in show order that is not a wildcard. */
export function primaryDomain<D extends Pick<Domain, 'kind' | 'dns' | 'hostname'>>(domains: D[]): D | undefined {
  // A wildcard (*.example.com) is no address to open (ADR 0061).
  return orderDomains(domains).find((d) => !d.hostname.startsWith('*.'))
}

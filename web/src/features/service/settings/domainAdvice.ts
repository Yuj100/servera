import type { Domain } from '@/lib/types'

/** The zone a domain's records are made in: "acme.dev" for "www.acme.dev" with the record "www". */
export function zoneOf(d: Pick<Domain, 'hostname' | 'records'>): string {
  const name = d.records?.[0]?.name
  return !name || name === '@' || name === d.hostname ? d.hostname : d.hostname.slice(name.length + 1)
}

/** What is to be done for a domain, or how it is when nothing is: one or two sentences. */
export function advice(d: Pick<Domain, 'hostname' | 'records' | 'dns'>): string {
  const { state, detail, dnsHost } = d.dns
  // The resolver's own words, without the addresses of its sockets.
  if (detail.startsWith('The DNS lookup failed')) return `${detail.replace(/\.$/, '').replace(/: .*: /, ': ')}. Servera asks again by itself.`
  const many = (d.records?.length ?? 0) > 1
  if (!d.records?.length || !['missing', 'elsewhere', 'unchecked'].includes(state)) return detail
  const inCloudflare = dnsHost === 'Cloudflare'
  const where = inCloudflare ? 'in Cloudflare' : `where ${zoneOf(d)} is managed`
  const make =
    state === 'elsewhere'
      ? `Change its DNS record to ${many ? 'these' : 'this one'} ${where}`
      : `Make ${many ? 'these DNS records' : 'this DNS record'} ${where}`
  // Behind the proxy its certificate cannot be issued.
  const grey = inCloudflare ? `, set to DNS only (grey cloud) until it is live` : ''
  return `${make}${grey}. Servera looks for ${many ? 'them' : 'it'} by itself.`
}

/** What a lookup found, without the dots DNS ends its names with: "CNAME shop.up.railway.app · A 66.33.22.110". */
export const foundText = (found: string[]) => found.map((f) => f.replace(/\.$/, '')).join(' · ')

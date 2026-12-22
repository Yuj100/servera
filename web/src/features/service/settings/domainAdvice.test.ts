import { describe, expect, it } from 'vitest'
import type { Domain } from '@/lib/types'
import { addressUnknown, advice, foundText, zoneOf } from './domainAdvice'

const domain = (hostname: string, names: string[], state: Domain['dns']['state'], more: Partial<Domain['dns']> = {}) => ({
  hostname,
  records: names.map((name) => ({ type: 'CNAME', name, value: 'shop.example.net' })),
  dns: { state, detail: 'As the server says it.', found: [], ...more } as Domain['dns'],
})

describe('zoneOf', () => {
  it('takes the record’s name off the domain', () => {
    expect(zoneOf(domain('www.acme.dev', ['www'], 'missing'))).toBe('acme.dev')
    expect(zoneOf(domain('*.stores.acme.co.uk', ['*.stores'], 'missing'))).toBe('acme.co.uk')
    expect(zoneOf(domain('acme.dev', ['@', '@'], 'missing'))).toBe('acme.dev')
    expect(zoneOf(domain('acme.dev', [], 'missing'))).toBe('acme.dev')
  })
})

describe('advice', () => {
  it('says what to do with the record, and where', () => {
    expect(advice(domain('www.acme.dev', ['www'], 'missing'))).toBe('Make this DNS record where acme.dev is managed. Servera looks for it by itself.')
    expect(advice(domain('acme.dev', ['@', '@'], 'unchecked'))).toBe('Make these DNS records where acme.dev is managed. Servera looks for them by itself.')
    expect(advice(domain('www.acme.dev', ['www'], 'elsewhere'))).toBe('Change its DNS record to this one where acme.dev is managed. Servera looks for it by itself.')
  })
  it('keeps the record out of Cloudflare’s proxy until the certificate is there', () => {
    expect(advice(domain('www.acme.dev', ['www'], 'missing', { dnsHost: 'Cloudflare' }))).toBe(
      'Make this DNS record in Cloudflare, set to DNS only (grey cloud) until it is live. Servera looks for it by itself.',
    )
  })
  it('says why a lookup failed without the resolver’s addresses', () => {
    const detail = 'The DNS lookup failed: lookup www.acme.dev on 1.1.1.1:53: read udp 172.21.0.4:47632->1.1.1.1:53: i/o timeout'
    expect(advice(domain('www.acme.dev', ['www'], 'error', { detail }))).toBe('The DNS lookup failed: i/o timeout. Servera asks again by itself.')
  })
  it('leaves the rest to the server, which knows why', () => {
    expect(advice(domain('www.acme.dev', ['www'], 'live'))).toBe('As the server says it.')
  })
  it('does not say twice that there is no record', () => {
    expect(advice(domain('shop.acme.dev', [], 'missing'))).toBe('Make an A record for shop.acme.dev with this server’s address.')
  })
  it('knows when it cannot say where the record leads', () => {
    expect(addressUnknown(domain('acme.dev', ['@'], 'missing'))).toBe(false)
    expect(addressUnknown({ records: [{ type: 'A', name: '@', value: "this server's public IP" }] })).toBe(true)
  })
})

describe('foundText', () => {
  it('drops the dot at the end of a name', () => {
    expect(foundText(['CNAME shop.up.railway.app.', 'A 66.33.22.110'])).toBe('CNAME shop.up.railway.app · A 66.33.22.110')
  })
})

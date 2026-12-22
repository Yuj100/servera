import { describe, expect, it } from 'vitest'
import type { PublishState } from '@/lib/types'
import { opens, publishStep, tokenTrouble } from './publish'

const state = (over: Partial<PublishState> = {}): PublishState => ({
  door: 'none',
  canPublish: true,
  canStop: false,
  panel: 'k7f3q.servera.run',
  base: 'k7f3q.servera.run',
  connected: true,
  zones: [{ name: 'example.com' }],
  addresses: [
    { service: 'web', project: 'Shop', environment: 'production', hostname: 'web-shop.k7f3q.servera.run', moves: true, protected: false },
    { service: 'web', project: 'Shop', environment: 'production', hostname: 'www.shop.test', moves: false, protected: true },
  ],
  open: false,
  ...over,
})

describe('publish', () => {
  it('asks for a token until one can publish', () => {
    expect(publishStep(state({ connected: false, zones: [] }))).toBe('token')
    expect(publishStep(state({ zones: [] }))).toBe('token')
    const short = state({ zones: [{ name: 'example.com', problem: 'the Cloudflare token cannot make tunnels' }] })
    expect(publishStep(short)).toBe('token')
    expect(tokenTrouble(short)).toContain('cannot make tunnels')
    expect(tokenTrouble(state({ connected: false }))).toBeUndefined()
  })
  it('goes on to the domain, also when one of them cannot be used', () => {
    expect(publishStep(state())).toBe('domain')
    expect(publishStep(state({ zones: [{ name: 'new.test', problem: 'it is not active at Cloudflare yet' }] }))).toBe('domain')
    expect(publishStep(state({ door: 'cloudflare' }))).toBe('opening')
  })
  it('says what everything will be called', () => {
    expect(opens(state(), 'example.com')).toEqual([
      { name: 'Dashboard', host: 'servera.example.com' },
      { name: 'web', host: 'web-shop.example.com', teamOnly: undefined },
      { name: 'web', host: 'www.shop.test', teamOnly: true },
    ])
    expect(opens(state())[1].host).toBe('web-shop.k7f3q.servera.run')
  })
})

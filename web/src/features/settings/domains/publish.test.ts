import { describe, expect, it } from 'vitest'
import type { PublishState } from '@/lib/types'
import { choices, opens, publishStep, tokenTrouble } from './publish'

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
  closing: false,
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
  it('offers the free name first, without a domain', () => {
    const free = { name: 'k7f3q.servera.run', accounts: [{ id: 'a1', name: 'Home' }] }
    const st = state({ zones: [], free })
    expect(publishStep(st)).toBe('domain')
    expect(choices(st)).toEqual([{ key: 'free a1', name: 'k7f3q.servera.run', kind: 'Free', account: 'a1' }])
    expect(opens(st, 'k7f3q.servera.run').map((o) => o.host)).toEqual(['k7f3q.servera.run', 'web-shop.k7f3q.servera.run', 'www.shop.test'])
    const two = state({ free: { ...free, accounts: [...free.accounts, { id: 'a2', name: 'Work' }] } })
    expect(choices(two).map((c) => `${c.name} ${c.kind ?? ''}`.trim())).toEqual(['k7f3q.servera.run Home', 'k7f3q.servera.run Work', 'example.com'])
    // A token made for a domain only: that way is open, and the other says what it takes.
    const short = state({ free: { name: 'k7f3q.servera.run', accounts: [], problem: 'the Cloudflare token lacks a permission: Cloudflare Pages' } })
    expect(publishStep(short)).toBe('domain')
    expect(choices(short).map((c) => c.name)).toEqual(['example.com'])
    expect(publishStep({ ...short, zones: [] })).toBe('token')
    expect(tokenTrouble({ ...short, zones: [] })).toContain('Cloudflare Pages')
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

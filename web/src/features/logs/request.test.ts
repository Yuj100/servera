import { describe, expect, it } from 'vitest'
import type { HTTPLogEntry } from '@/lib/types'
import { facts, matcher, merged, requestLine } from './request'

const request = (s: number, o: Partial<HTTPLogEntry> = {}): HTTPLogEntry => ({
  ts: `2026-03-04T12:00:${String(s).padStart(2, '0')}.120Z`,
  host: 'shop.example.com',
  method: 'GET',
  path: '/v1/orders?limit=20',
  proto: 'HTTP/2.0',
  status: 200,
  durationMs: 12.4,
  bytes: 1300,
  clientIp: '203.0.113.7',
  userAgent: 'curl/8.7',
  ...o,
})

describe('requests', () => {
  it('are put before the ones that are there, each once', () => {
    const first = merged([], [request(3), request(2), request(2), request(1)])
    expect(first).toHaveLength(4)
    const next = merged(first, [request(5), request(4), request(3)])
    expect(next.map((r) => r.ts.slice(17, 19))).toEqual(['05', '04', '03', '02', '02', '01'])
    // Nothing new: the same list, so nothing is drawn again.
    expect(merged(next, [request(5)])).toBe(next)
  })

  it('have a key an address can hold, the same whenever they are read', () => {
    const read = () => merged([], [request(2), request(2), request(1), request(1, { path: '/v1/orders?limit=21' })]).map((r) => r.key)
    expect(new Set(read()).size).toBe(4)
    expect(read()).toEqual(read())
    for (const key of read()) expect(key).toMatch(/^[0-9a-z]{1,16}$/)
  })

  it('stand by their time when a server answers late', () => {
    const have = merged([], [request(9), request(4)])
    expect(merged(have, [request(6, { node: 'two' })]).map((r) => r.ts.slice(17, 19))).toEqual(['09', '06', '04'])
  })

  it('are found by any of their words, a class of statuses, and what is left out', () => {
    const found = (q: string, o?: Partial<HTTPLogEntry>) => matcher(q)(request(1, o))
    expect(found('')).toBe(true)
    expect(found('get orders')).toBe(true)
    expect(found('shop.example.com/v1')).toBe(true)
    expect(found('POST orders')).toBe(false)
    expect(found('5xx', { status: 502 })).toBe(true)
    expect(found('5xx')).toBe(false)
    expect(found('404', { status: 404 })).toBe(true)
    expect(found('-curl')).toBe(false)
    expect(found('-5xx -bot')).toBe(true)
    expect(found('203.0.113.7')).toBe(true)
  })

  it('fail from 500 on', () => {
    const [r] = merged([], [request(1, { status: 503, durationMs: 1300 })])
    expect(requestLine(r)).toMatchObject({ text: '/v1/orders?limit=20', error: true, cells: { method: 'GET', status: '503', took: '1.3 s' } })
    expect(requestLine(merged([], [request(1, { status: 404 })])[0]).error).toBe(false)
  })

  it('have only the facts that are known', () => {
    expect(facts(request(1)).map((f) => f.name)).toEqual(['Status', 'Duration', 'Size', 'Domain', 'IP', 'User agent', 'Protocol'])
  })
})

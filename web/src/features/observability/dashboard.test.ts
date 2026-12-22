import { describe, expect, it } from 'vitest'
import type { DashboardBlock } from '@/lib/types'
import { added, drawsItself, inMenu, moved, standard, titleOf } from './dashboard'

const b = (kind: DashboardBlock['kind'], title = '', more: Partial<DashboardBlock> = {}): DashboardBlock => ({ id: `${kind}${title}`, kind, title, ...more })

describe('what Health shows by itself', () => {
  it('leaves the requests out where nothing has a domain', () => {
    expect(standard(true).map((x) => x.kind)).toEqual(['requests', 'latency', 'cpu', 'memory'])
    expect(standard(false).map((x) => x.kind)).toEqual(['cpu', 'memory'])
  })
  it('stands until someone arranged something', () => {
    const simple = [b('usage', 'Resource Usage'), b('logs', 'Error Logs', { errorsOnly: true }), b('cpu', 'CPU Usage'), b('memory', 'Memory Usage'), b('egress', 'Network Egress'), b('disk', 'Disk Usage'), b('requests', 'HTTP Requests'), b('latency', 'HTTP Latency')]
    expect(drawsItself([])).toBe(true)
    // The old ready-made dashboard was one press, not an arrangement; anything done to it is one.
    expect(drawsItself(simple)).toBe(true)
    expect(drawsItself(simple.map((x) => (x.kind === 'cpu' ? { ...x, wide: true } : x)))).toBe(false)
    expect(drawsItself(simple.map((x) => (x.kind === 'cpu' ? { ...x, title: 'How busy' } : x)))).toBe(false)
    expect(drawsItself(simple.slice(1))).toBe(false)
    expect(drawsItself([b('cpu')])).toBe(false)
  })
  it('stands again once everything is put back', () => {
    expect(drawsItself(standard(true))).toBe(true)
    expect(drawsItself(standard(false))).toBe(true)
    expect(drawsItself(moved(standard(true), 'cpu', 0))).toBe(false)
  })
})

describe('names', () => {
  it('keeps what a person wrote and renews what they did not', () => {
    expect(titleOf(b('egress', 'Network Egress'))).toBe('Data sent')
    expect(titleOf(b('logs', 'Error Logs', { errorsOnly: true }))).toBe('Errors')
    expect(titleOf(b('logs', 'Errors', { errorsOnly: false }))).toBe('Logs')
    expect(titleOf(b('cpu', 'How busy'))).toBe('How busy')
    expect(titleOf(b('cpu'))).toBe('CPU')
  })
  it('has a capital for every word in a menu', () => {
    expect([inMenu('Response time'), inMenu('CPU'), inMenu('Data sent')]).toEqual(['Response Time', 'CPU', 'Data Sent'])
  })
})

describe('arranging', () => {
  const four = standard(true)
  it('moves a block to a place among the others', () => {
    expect(moved(four, 'memory', 0).map((x) => x.id)).toEqual(['memory', 'requests', 'latency', 'cpu'])
    expect(moved(four, 'requests', 3).map((x) => x.id)).toEqual(['latency', 'cpu', 'memory', 'requests'])
    expect(moved(four, 'cpu', 2).map((x) => x.id)).toEqual(four.map((x) => x.id))
    expect(moved(four, 'gone', 1)).toBe(four)
  })
  it('gives what is added an id of its own', () => {
    const five = [...four, added(four, 'cpu')]
    expect(new Set([...five, added(five, 'cpu')].map((x) => x.id)).size).toBe(6)
    // Even after one before it was removed.
    const fewer = five.slice(1)
    expect(fewer.map((x) => x.id)).not.toContain(added(fewer, 'cpu').id)
  })
})

import { describe, expect, it } from 'vitest'
import type { HomeMove } from '@/lib/types'
import { addressNote, cancellable, failedLately, moveSteps, opensTo } from './home'

const move = (m: Partial<HomeMove> = {}): HomeMove => ({
  attempt: 'a',
  fromId: '1',
  fromName: 'small',
  toId: '2',
  toName: 'big',
  state: 'running',
  step: 'prepare',
  startedAt: '2026-12-23T10:00:00Z',
  updatedAt: '2026-12-23T10:00:00Z',
  ...m,
})
const states = (m: HomeMove, away?: boolean) => moveSteps(m, away).map((s) => s.state)

describe('the move of Servera itself', () => {
  it('goes through its steps', () => {
    expect(states(move({ step: 'check' }))).toEqual(['now', 'later', 'later'])
    expect(states(move({ step: 'hold' }))).toEqual(['now', 'later', 'later'])
    expect(states(move({ step: 'switch' }))).toEqual(['done', 'now', 'later'])
    expect(states(move({ step: 'follow' }))).toEqual(['done', 'done', 'now'])
    expect(states(move({ step: 'done', state: 'done' }))).toEqual(['done', 'done', 'done'])
  })
  it('takes no answer for the change, whatever was said last', () => {
    expect(states(move({ step: 'hold' }), true)).toEqual(['done', 'now', 'later'])
    expect(states(move({ step: 'follow' }), true)).toEqual(['done', 'done', 'now'])
  })
  it('says how far it is, what it waits for and how long Servera will be away', () => {
    const [copy, start] = moveSteps(move({ percent: 40, detail: 'Copying the buckets', expectedSeconds: 22 }))
    expect([copy.value, copy.note, start.note]).toEqual(['40%', 'Copying the buckets', 'Servera is away for about 25 seconds'])
    expect(moveSteps(move({ step: 'hold', waitsFor: ['a backup of db', 'a build of web'] }))[0].note).toBe('Waits for a backup of db, a build of web')
    expect(moveSteps(move({ expectedSeconds: 600 }))[1].note).toBe('Servera is away for about 10 minutes')
  })
  it('can be called off until Servera steps aside', () => {
    expect(['check', 'prepare', 'hold', 'switch', 'start', 'follow'].filter((step) => cancellable(move({ step: step as HomeMove['step'] })))).toEqual(['check', 'prepare', 'hold'])
    expect(cancellable(move({ state: 'failed' }))).toBe(false)
  })
  it('tells of a failure for a day', () => {
    const at = Date.parse('2026-12-23T10:00:00Z')
    const m = move({ state: 'failed', endedAt: '2026-12-23T10:00:00Z' })
    expect([failedLately(m, at + 3_600_000), failedLately(m, at + 90_000_000), failedLately(move(), at)]).toEqual([true, false, false])
  })
})

it('says what keeps the address where it was', () => {
  expect(addressNote({ through: 'mac', throughId: '1', step: 'certificate', problem: 'big does not answer: open TCP 443' })).toBe('big does not answer: open TCP 443')
  expect(addressNote({ through: 'mac', throughId: '1', step: 'pointed' })).toMatch(/leads here now/)
})

it('says where a private installation opens when it moves', () => {
  expect(opensTo('none', 'https://k7f3q.servera.run')).toBe('k7f3q.servera.run')
  expect([opensTo('address', 'https://panel.example.com'), opensTo('cloudflare', 'https://panel.example.com'), opensTo('none', undefined)]).toEqual([undefined, undefined, undefined])
})

import { describe, expect, it } from 'vitest'
import { clockTime } from '@/lib/format'
import { allowLabel, askedLines, outcomeOf, titleOf, type Approval } from './words'

const now = new Date('2026-12-22T09:00:00Z').getTime()
const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
const clock = (iso: string) => clockTime(iso, { seconds: false })

const asked: Approval = {
  id: '1', state: 'waiting', asker: 'Claude Code', token: 'CLI on laptop', what: 'delete postgres in shop / production', facts: [],
  canAnswer: true, createdAt: at(-2), expiresAt: at(8), url: '',
}

describe('a question', () => {
  it('is the title, and names its token and its end', () => {
    expect(titleOf(asked)).toBe('Claude Code wants to delete postgres in shop / production')
    expect(askedLines(asked, now)).toEqual(['Token “CLI on laptop” · 2 min ago', `Without an answer it is refused at ${clock(at(8))}`])
  })
  it('says when it is not yours to answer', () => {
    expect(askedLines({ ...asked, canAnswer: false }, now)[0]).toBe('Your role here cannot answer this')
  })
  it('says for how much a yes is', () => {
    expect(allowLabel(asked)).toBe('Allow Once')
    expect(allowLabel({ ...asked, forMinutes: 60 })).toBe('Allow for an Hour')
  })
})

describe('an answer', () => {
  it('given here says only what follows', () => {
    const a: Approval = { ...asked, state: 'allowed', decidedBy: 'Ada', decidedAt: at(0) }
    expect(outcomeOf(a, true, now)).toBe('Claude Code goes on by itself.')
    expect(outcomeOf({ ...a, forMinutes: 60, expiresAt: at(60) }, true, now)).toBe(`Claude Code can work in this database until ${clock(at(60))}.`)
    expect(outcomeOf({ ...a, state: 'refused' }, true, now)).toBe('Claude Code is told to stop.')
  })
  it('given elsewhere, or a while ago, says what it was about and by whom', () => {
    const a: Approval = { ...asked, state: 'refused', decidedBy: 'Ada', decidedOn: 'Ada’s iPhone', decidedAt: at(-1) }
    expect(outcomeOf(a, false, now)).toBe('Claude Code wanted to delete postgres in shop / production. Ada answered on Ada’s iPhone, 1 min ago.')
  })
  it('that never came is a no', () => {
    const a: Approval = { ...asked, state: 'expired', canAnswer: false }
    expect(titleOf(a)).toBe('Nobody Answered')
    expect(outcomeOf(a, false, now)).toBe('Claude Code wanted to delete postgres in shop / production. It was refused, and nothing was changed.')
  })
})

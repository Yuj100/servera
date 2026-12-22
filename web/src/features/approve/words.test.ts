import { describe, expect, it } from 'vitest'
import { clockTime } from '@/lib/format'
import { allowLabel, askedLines, outcomeOf, titleOf, type Approval } from './words'

const now = new Date('2026-12-22T09:00:00Z').getTime()
const at = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
const clock = (iso: string) => clockTime(iso, { seconds: false })

const asked: Approval = {
  id: '1', state: 'waiting', asker: 'Claude Code', token: 'CLI on laptop', what: 'delete postgres in shop / production', facts: [],
  canAnswer: true, canTakeBack: false, used: false, createdAt: at(-2), expiresAt: at(8), url: '',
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
  const allowed: Approval = { ...asked, state: 'allowed', decidedBy: 'Ada', decidedAt: at(-1), expiresAt: at(9) }
  it('given here says only what follows, and until when', () => {
    expect(outcomeOf(allowed, true, now)).toBe(`Claude Code can do this once, until ${clock(at(9))}.`)
    expect(outcomeOf({ ...allowed, used: true }, true, now)).toBe('It went ahead.')
    expect(outcomeOf({ ...allowed, forMinutes: 60, expiresAt: at(60) }, true, now)).toBe(`Claude Code can work in this database until ${clock(at(60))}.`)
    expect(outcomeOf({ ...allowed, state: 'refused' }, true, now)).toBe(`The same is refused until ${clock(at(9))}.`)
  })
  it('given elsewhere, or a while ago, says what it was about and by whom', () => {
    const said = 'Claude Code wanted to delete postgres in shop / production. Ada answered on Ada’s iPhone, 1 min ago.'
    const a: Approval = { ...allowed, decidedOn: 'Ada’s iPhone', expiresAt: at(-0.5) }
    expect(outcomeOf({ ...a, state: 'refused' }, false, now)).toBe(said)
    expect(outcomeOf(a, false, now)).toBe(`${said} It was not done in time.`)
    expect(outcomeOf({ ...a, forMinutes: 60 }, false, now)).toBe(`${said} The hour is over.`)
  })
  it('that never came is a no', () => {
    const a: Approval = { ...asked, state: 'expired', canAnswer: false }
    expect(titleOf(a)).toBe('Nobody Answered')
    expect(outcomeOf(a, false, now)).toBe('Claude Code wanted to delete postgres in shop / production. It was refused, and nothing was changed.')
  })
})

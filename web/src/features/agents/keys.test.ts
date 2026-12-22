import { describe, expect, it } from 'vitest'
import type { APIToken } from '@/lib/types'
import { agentNamed, setUpCommands, setUpPrompt, setUpWithToken, AGENTS } from './agents'
import { arrivedSince, factsOf, keysOf } from './keys'

const NOW = Date.parse('2026-07-10T12:00:00Z')
const day = (n: number) => new Date(NOW + n * 86_400_000).toISOString()

let n = 0
const token = (name: string, over: Partial<APIToken> = {}): APIToken => ({
  id: `t${++n}`,
  name,
  prefix: 'srv_abcd',
  role: null,
  projects: null,
  createdAt: day(-30),
  lastUsedAt: null,
  expiresAt: null,
  asks: true,
  ...over,
})

describe('keysOf', () => {
  it('makes one row of the sign-ins from one computer, and one of each token', () => {
    const rows = keysOf(
      [
        token('CLI on laptop.local', { lastUsedAt: day(-2) }),
        token('CLI on laptop', { lastUsedAt: day(-1) }),
        token('Claude Code on laptop', { lastUsedAt: day(-3) }),
        token('CI', { lastUsedAt: day(-4) }),
        token('CI', { lastUsedAt: day(-5) }),
      ],
      NOW,
    )
    expect(rows.map((r) => [r.name, r.tokens.length, r.signIn, r.agent])).toEqual([
      ['CLI on laptop', 2, true, undefined],
      ['Claude Code on laptop', 1, true, 'claude'],
      ['CI', 1, false, undefined],
      ['CI', 1, false, undefined],
    ])
    expect(rows[0].lastUsed).toBe(day(-1))
  })

  it('does not take a limited token for a sign-in, whatever its name', () => {
    expect(keysOf([token('CLI on laptop', { role: 'viewer' })], NOW)[0].signIn).toBe(false)
    expect(keysOf([token('CLI on laptop', { projects: ['p1', 'p2'] })], NOW)[0].signIn).toBe(false)
  })

  it('knows an agent that signed in for one project, and keeps it apart from the others of its computer', () => {
    const rows = keysOf([token('Claude Code on laptop', { projects: ['p1'] }), token('Claude Code on laptop', { projects: ['p2'] }), token('Claude Code on laptop')], NOW)
    expect(rows.map((r) => [r.signIn, r.tokens.length])).toEqual([[true, 1], [true, 1], [true, 1]])
  })

  it('says which do what loses data without a yes, and nothing of what only reads', () => {
    const of = (...ts: APIToken[]) => keysOf(ts, NOW)[0].doesNotAsk
    expect(of(token('CLI on laptop'), token('CLI on laptop', { asks: false }))).toBe(true)
    expect(of(token('CI'))).toBe(false)
    expect(of(token('CI', { asks: false, role: 'viewer' }))).toBe(false)
  })

  it('puts what was used last first, a new one where it was made, and what ended last', () => {
    const rows = keysOf(
      [
        token('ended', { lastUsedAt: day(-1), expiresAt: day(-1) }),
        token('old', { lastUsedAt: day(-9) }),
        token('new', { createdAt: day(-2) }),
        token('ending', { lastUsedAt: day(-5), expiresAt: day(3) }),
      ],
      NOW,
    )
    expect(rows.map((r) => [r.name, r.state])).toEqual([
      ['new', 'live'],
      ['ending', 'soon'],
      ['old', 'live'],
      ['ended', 'expired'],
    ])
  })

  it('lives as long as the last of its sign-ins', () => {
    expect(keysOf([token('CLI on a', { expiresAt: day(-1) }), token('CLI on a', { expiresAt: day(20) })], NOW)[0]).toMatchObject({ state: 'live', expiresAt: day(20) })
    expect(keysOf([token('CLI on a', { expiresAt: day(-1) }), token('CLI on a')], NOW)[0]).toMatchObject({ state: 'live', expiresAt: null })
  })
})

describe('factsOf', () => {
  const facts = (t: APIToken) => factsOf(keysOf([t], NOW)[0], (id) => ({ p1: 'Shop', p2: 'Blog' })[id] ?? '?')

  it('says what a token may do, and where', () => {
    expect(facts(token('CI', { role: 'member', projects: ['p1', 'p2'] })).slice(0, 2)).toEqual(['srv_abcd…', 'Deploy · Shop, Blog'])
    expect(facts(token('CI')).slice(1)).toEqual(['Same as yours · all projects', expect.stringMatching(/^Created /), 'Never expires'])
  })

  it('says of a sign-in only when it was made', () => {
    expect(facts(token('CLI on laptop'))).toEqual([expect.stringMatching(/^Signed in /)])
    expect(facts(token('Codex on laptop', { projects: ['p1'], expiresAt: day(30) }))).toEqual(['Only Shop', expect.stringMatching(/^Signed in /), expect.stringMatching(/^Expires /)])
  })
})

describe('arrivedSince', () => {
  it('finds the sign-in that was not there before, and no token a person made', () => {
    const [cli, made, agent] = [token('CLI on laptop'), token('CI'), token('Codex on laptop')]
    const before = new Set([cli.id])
    expect(arrivedSince([cli, made], before)).toBeUndefined()
    expect(arrivedSince([cli, made, agent], before)).toBe(agent)
  })
})

describe('agents', () => {
  it('knows an agent by a token’s name', () => {
    expect(agentNamed('Claude Code on laptop')?.id).toBe('claude')
    expect(agentNamed('gemini-reviewer')?.id).toBe('gemini')
    expect(agentNamed('CI')).toBeUndefined()
  })

  it('tells every agent where this Servera is', () => {
    const origin = 'https://servera.example.com'
    expect(setUpPrompt(origin)).toContain(`curl -fsSL ${origin}/cli/install.sh | sh`)
    expect(setUpPrompt(origin)).toContain(`servera login ${origin}`)
    for (const a of AGENTS) {
      expect(setUpCommands(origin, a).split('\n')).toEqual([`curl -fsSL ${origin}/cli/install.sh | sh`, `servera login ${origin}`, a.install])
      expect(setUpWithToken(origin, a)).toContain('export SERVERA_TOKEN=')
    }
    expect(setUpCommands(origin).split('\n')).toHaveLength(2)
  })
})

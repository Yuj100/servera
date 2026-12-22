import { expect, it } from 'vitest'
import type { APIToken } from '@/lib/types'
import { accessFor, doesNotAsk, factsOf, noteOf, tokensOf, waysToUse } from './tokens'

const NOW = Date.parse('2026-03-10T12:00:00Z')
const token = (id: string, o: Partial<APIToken> = {}): APIToken => ({
  id,
  name: id,
  prefix: 'srv_1a2b',
  asks: true,
  role: 'member',
  projects: ['shop'],
  createdAt: '2026-01-01T00:00:00Z',
  lastUsedAt: null,
  expiresAt: null,
  ...o,
})

it('lists what was made for this project alone, the last used first and the ended last', () => {
  const rows = tokensOf(
    [
      token('all', { projects: null }),
      token('both', { projects: ['shop', 'blog'] }),
      token('ended', { lastUsedAt: '2026-03-01T00:00:00Z', expiresAt: '2026-03-02T00:00:00Z' }),
      token('old', { lastUsedAt: '2026-02-01T00:00:00Z' }),
      token('soon', { lastUsedAt: '2026-03-09T00:00:00Z', expiresAt: '2026-03-12T00:00:00Z' }),
      token('new', { createdAt: '2026-03-10T11:59:00Z' }),
    ],
    'shop',
    NOW,
  )
  expect(rows.map((t) => [t.id, t.state])).toEqual([
    ['new', 'live'],
    ['soon', 'soon'],
    ['old', 'live'],
    ['ended', 'expired'],
  ])
})

it('says what a token may do and until when', () => {
  const [t] = tokensOf([token('ci', { role: null, expiresAt: '2026-03-20T00:00:00Z' })], 'shop', NOW)
  expect(factsOf(t)[0]).toBe('srv_1a2b…')
  expect(factsOf(t)[1]).toBe('Full')
  expect(factsOf(t)[3]).toMatch(/^Expires .*Mar/)
})

it('writes the settings of an agent as JSON', () => {
  const ways = waysToUse('srv_secret', 'https://panel.example.com')
  expect(ways.shell).toContain('SERVERA_TOKEN=srv_secret')
  expect(JSON.parse(ways.agent).mcpServers.servera.env).toEqual({ SERVERA_URL: 'https://panel.example.com', SERVERA_TOKEN: 'srv_secret' })
})

it('says under its name that a token does not ask, or ends soon', () => {
  const note = (o: Partial<APIToken>) => {
    const [t] = tokensOf([token('a', o)], 'shop', NOW)
    return noteOf({ ...t, doesNotAsk: doesNotAsk(t) })
  }
  expect(note({})).toBeFalsy()
  expect(note({ asks: false })).toBe('Does Not Ask')
  expect(note({ asks: false, role: 'viewer' })).toBeFalsy()
  expect(note({ asks: false, expiresAt: '2026-03-12T12:00:00Z' })).toMatch(/^Stops working .* · Does Not Ask$/)
  expect(note({ asks: false, expiresAt: '2026-03-01T12:00:00Z' })).toBeFalsy()
})

it('offers no more than one may do oneself', () => {
  const offered = (...args: Parameters<typeof accessFor>) => accessFor(...args).map((a) => a.role)
  expect(offered(['viewer'], false)).toEqual(['viewer'])
  expect(offered(['viewer'], true)).toEqual(['viewer'])
  expect(offered([], false)).toEqual(['viewer'])
  expect(offered(['member'], true)).toEqual(['member', 'viewer'])
  expect(offered(['viewer', 'member'], false)).toEqual(['member', 'viewer', ''])
  expect(offered(['owner', 'viewer'], false)).toEqual(['member', 'viewer', 'admin', ''])
  expect(offered(['admin'], true)).toEqual(['member', 'viewer', 'admin'])
})

import { expect, test } from 'vitest'
import type { StandbyStatus, TakeoverView } from '@/lib/types'
import { standbySays, takeoverSays, votersOf } from './standby'

const NOW = Date.parse('2026-12-22T12:00:00Z')
const status = (p: Partial<StandbyStatus>) => ({ state: 'streaming', node: 'hel1-b', lagBytes: 0, lagSeconds: 0, ...p }) as StandbyStatus
const voter = (name: string, voting = true) => ({ nodeId: name, name, online: voting, voting })
const takeover = (p: Partial<TakeoverView>) => ({ automatic: true, available: false, fresh: true, mode: 'sync', voters: [voter('fsn1-a'), voter('hel1-b'), voter('nbg1-c')], ...p }) as TakeoverView

test('says where the standby is and how it does', () => {
  expect(standbySays(status({ state: 'none' }))).toEqual({ value: 'None' })
  expect(standbySays(status({ sync: 'sync' }))).toEqual({ value: 'In sync on hel1-b' })
  expect(standbySays(status({ state: 'copying' }))).toEqual({ value: 'Copying to hel1-b', busy: true })
  expect(standbySays(status({ sync: 'async', lagBytes: 12_582_912 }))).toEqual({ value: 'Catching up on hel1-b · 12 MB behind', busy: true })
  expect(standbySays(status({ state: 'catching-up' })).value).toBe('Catching up on hel1-b')
  expect(standbySays(status({ state: 'disconnected' })).problem).toMatch(/not connected/)
  expect(standbySays(status({ state: 'needs-copy' })).problem).toMatch(/add it again/)
})

test('only says where it is once the database is lost', () => {
  // What to do about it is said first on the page.
  expect(standbySays(status({ state: 'disconnected', primaryLost: true }))).toEqual({ value: 'On hel1-b' })
})

test('is quiet when a takeover is ready', () => {
  expect(takeoverSays(takeover({}), NOW)).toBeUndefined()
  expect(votersOf(takeover({}))).toBe('fsn1-a, hel1-b and nbg1-c decide together that the server is lost.')
})

test('says what keeps it from taking over', () => {
  expect(takeoverSays(takeover({ mode: 'alone' }), NOW)).toEqual({ text: 'Not ready: the standby has to catch up first.', warning: true })
  expect(takeoverSays(takeover({ fresh: false, readAt: '2026-12-22T11:57:00Z' }), NOW)?.text).toBe('Most of the servers that decide cannot be reached from here for 3 min. They still decide among themselves.')
  expect(takeoverSays(takeover({ voters: [voter('fsn1-a'), voter('hel1-b'), voter('nbg1-c', false)] }), NOW)?.text).toBe('nbg1-c cannot vote.')
  expect(takeoverSays(takeover({ fenced: ['fsn1-a'] }), NOW)).toEqual({ text: 'fsn1-a stopped its copy after it was cut off or replaced.', warning: false })
})

test('says why it cannot be turned on', () => {
  const off = takeover({ automatic: false, voters: [], reason: 'automatic takeover needs three servers that can vote (2 can)' })
  expect(takeoverSays(off, NOW)).toEqual({ text: 'Automatic takeover needs three servers that can vote (2 can).', warning: false })
  expect(takeoverSays({ ...off, available: true, reason: undefined }, NOW)).toBeUndefined()
  expect(votersOf(off)).toBeUndefined()
})

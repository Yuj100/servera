import { expect, it } from 'vitest'
import { concerns, daysLeft, deletedSince } from './deleted'
import type { Deleted } from './types'

const gone = (name: string, deletedAt: string) => ({ id: name, name, deletedAt }) as Deleted

it('tells a new delete from what came back into the list with its project', () => {
  const qa = gone('qa', '2026-12-20T10:00:00Z')
  const shop = gone('shop', '2026-12-22T08:00:00.5Z')
  const seen = Date.parse(shop.deletedAt)
  // The project was put back, and what was deleted in it before stands in the list on its own again.
  expect(deletedSince([qa], seen)).toEqual([])
  const redis = gone('redis', '2026-12-22T08:00:01.25Z')
  expect(deletedSince([redis, shop, qa], seen)).toEqual([redis])
  expect(deletedSince([redis], 0)).toEqual([redis])
})

it('is told on the list of projects and in its own project, nowhere else', () => {
  const d = { projectId: 'p1' }
  expect(['/', '/projects/p1', '/projects/p1/logs', '/projects/p2', '/settings/you'].map((path) => concerns(d, path))).toEqual([true, true, true, false, false])
})

it('says a week with seven days, down to the last one', () => {
  const [deletedAt, keptUntil] = ['2026-12-15T17:20:23.000Z', '2026-12-22T17:20:23.000Z']
  const after = (hours: number) => daysLeft({ deletedAt, keptUntil }, Date.parse(deletedAt) + hours * 3_600_000)
  expect([after(0), after(0.01), after(23), after(25)]).toEqual([7, 7, 7, 6])
  expect([after(143), after(145), after(167)]).toEqual([2, 1, 1])
  // The clock of this computer is behind the server's.
  expect(after(-0.1)).toBe(7)
})

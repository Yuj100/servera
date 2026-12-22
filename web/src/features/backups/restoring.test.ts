import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { ApiError } from '@/lib/api'
import { follow, type Restore } from './restoring'

const before = '2026-12-22T10:00:00Z'
const mine: Restore = { kind: 'backup', startedAt: '2026-12-22T12:00:00Z' }
const done: Restore = { ...mine, finishedAt: '2026-12-22T12:05:00Z' }
const old: Restore = { ...done, startedAt: before }
const cut = new ApiError(0, 'away')

/** Gives these answers in turn, and the last one from then on. */
const says = (...all: (Restore | undefined | Error)[]) => {
  let i = 0
  return vi.fn(async () => {
    const a = all[Math.min(i++, all.length - 1)]
    if (a instanceof Error) throw a
    return a
  })
}
const ends = async (p: Promise<Restore>) => {
  const end = p.then((r) => r, (e: Error) => e.message)
  await vi.advanceTimersByTimeAsync(10 * 60_000)
  return end
}

beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

test('a restore is asked for once and followed to its end, also while Servera is away', async () => {
  const begin = vi.fn(async () => {})
  expect(await ends(follow(begin, says(mine, cut, new ApiError(502, ''), mine, done), before))).toEqual(done)
  expect(begin).toHaveBeenCalledTimes(1)
})

test('one whose answer was cut off is followed when it runs', async () => {
  const begin = says(cut)
  expect(await ends(follow(begin, says(cut, cut, mine, done), before))).toEqual(done)
  expect(begin).toHaveBeenCalledTimes(1)
})

test('one that never began, was refused or failed says so', async () => {
  expect(await ends(follow(says(cut), says(old), before))).toBe('away')
  expect(await ends(follow(says(cut), says(cut), before))).toBe('away')
  expect(await ends(follow(says(new ApiError(409, 'not now')), says(mine), before))).toBe('not now')
  expect(await ends(follow(says(undefined), says(mine, { ...done, error: 'damaged' }), before))).toBe('damaged')
})

test('one that a restart broke off says so', async () => {
  expect(await ends(follow(says(undefined), says(mine, undefined), before))).toMatch(/^Servera restarted/)
})

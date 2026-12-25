import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { challengeFrom, FRESH } from './challenge'

beforeEach(() => void vi.useFakeTimers())
afterEach(() => void vi.useRealTimers())

const numbered = () => {
  let n = 0
  return vi.fn(async () => ({ publicKey: { challenge: ++n } }))
}

test('the one that waits is used, and asked for once', async () => {
  const ask = numbered()
  const c = challengeFrom(ask)
  expect(ask).not.toHaveBeenCalled()
  expect(await Promise.all([c.get(), c.get()])).toEqual([{ challenge: 1 }, { challenge: 1 }])
  vi.advanceTimersByTime(FRESH)
  expect(await c.get()).toEqual({ challenge: 1 })
})

test('an old one is changed', async () => {
  const c = challengeFrom(numbered())
  expect(c.old()).toBe(false)
  await c.get()
  vi.advanceTimersByTime(FRESH + 1)
  expect(c.old()).toBe(true)
  expect(await c.get()).toEqual({ challenge: 2 })
  expect(c.old()).toBe(false)
})

test('one that was answered is not used again', async () => {
  const c = challengeFrom(numbered())
  await c.get()
  c.spent()
  expect(await c.get()).toEqual({ challenge: 2 })
})

test('one that did not come is asked for again', async () => {
  const ask = numbered()
  ask.mockRejectedValueOnce(new Error('away'))
  const c = challengeFrom(ask)
  await expect(c.get()).rejects.toThrow('away')
  expect(await c.get()).toEqual({ challenge: 1 })
})

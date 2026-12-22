import { afterEach, beforeEach, expect, test, vi } from 'vitest'

let status = 200
let hangs = false

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetModules()
  status = 200
  hangs = false
  vi.stubGlobal('document', { hidden: false })
  // The clock of the test does not move AbortSignal.timeout: the hanging one gives up by itself.
  vi.stubGlobal('fetch', () =>
    hangs ? new Promise((_, no) => setTimeout(() => no(new Error('late')), 5000)) : status === 0 ? Promise.reject(new TypeError('Failed to fetch')) : Promise.resolve({ status }),
  )
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('one lost answer says nothing', async () => {
  const a = await import('./answers')
  a.unanswered()
  await vi.advanceTimersByTimeAsync(20_000)
  expect(a.nobodyAnswers()).toBe(false)
})

test('nobody answers until somebody does, whoever asked', async () => {
  const a = await import('./answers')
  const turns: boolean[] = []
  a.onAnswering(() => turns.push(a.nobodyAnswers()))
  status = 502
  a.unanswered()
  await vi.advanceTimersByTimeAsync(9000)
  expect(turns).toEqual([true])
  a.answered()
  expect(turns).toEqual([true, false])
})

test('a question that waits is a silence only when nothing else was answered either', async () => {
  const a = await import('./answers')
  hangs = true
  a.waiting()
  await vi.advanceTimersByTimeAsync(9000)
  a.answered()
  await vi.advanceTimersByTimeAsync(9000)
  expect(a.nobodyAnswers()).toBe(false)
  a.waiting()
  await vi.advanceTimersByTimeAsync(16_000)
  expect(a.nobodyAnswers()).toBe(true)
})

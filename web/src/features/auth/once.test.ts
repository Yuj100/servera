import { expect, test, vi } from 'vitest'
import { once } from './once'

test('what is under way is not begun again, and can be tried again when it failed', async () => {
  const one = once()
  let fail = (_: Error) => {}
  const run = vi.fn(() => new Promise((_, no) => (fail = no)))
  const first = one(run)
  await one(run)
  expect(run).toHaveBeenCalledTimes(1)
  fail(new Error('no'))
  await expect(first).resolves.toBeUndefined()
  void one(run)
  expect(run).toHaveBeenCalledTimes(2)
})

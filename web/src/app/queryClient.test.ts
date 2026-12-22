import { onlineManager } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { ApiError } from '@/lib/api'
import { keys } from '@/lib/queries'
import { queryClient } from './queryClient'

beforeEach(() => {
  queryClient.mount()
  onlineManager.setOnline(false)
})
afterEach(() => {
  onlineManager.setOnline(true)
  queryClient.unmount()
  queryClient.clear()
  vi.useRealTimers()
})

const press = (mutationFn: () => Promise<string>) =>
  queryClient.getMutationCache().build(queryClient, { mutationFn, meta: { silent: true } }).execute(undefined)

test('a server on this same computer is asked without a network', async () => {
  await expect(queryClient.fetchQuery({ queryKey: keys.me, queryFn: async () => 'read' })).resolves.toBe('read')
  await expect(press(async () => 'done')).resolves.toBe('done')
})

test('what a person presses is refused at once when nobody answers', async () => {
  await expect(press(() => Promise.reject(new ApiError(0, 'nobody')))).rejects.toThrow('nobody')
})

test('a page keeps what it shows while there is no network, and reads it again after', async () => {
  vi.useFakeTimers()
  queryClient.setQueryData(keys.me, 'before')
  const answer = vi.fn(() => (onlineManager.isOnline() ? Promise.resolve('after') : Promise.reject(new ApiError(0, 'nobody'))))
  const reading = queryClient.fetchQuery({ queryKey: keys.me, queryFn: answer, staleTime: 0 })
  await vi.advanceTimersByTimeAsync(60_000)
  expect(queryClient.getQueryState(keys.me)).toMatchObject({ status: 'success', data: 'before' })
  onlineManager.setOnline(true)
  await vi.advanceTimersByTimeAsync(5_000)
  await expect(reading).resolves.toBe('after')
})

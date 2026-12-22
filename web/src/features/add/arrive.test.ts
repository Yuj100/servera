import { createMemoryHistory } from '@tanstack/react-router'
import { toast } from 'sonner'
import { beforeEach, expect, it, vi } from 'vitest'
import { arrive, staying } from './arrive'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
beforeEach(() => vi.clearAllMocks())

it('knows that a page was left, also by whoever came back to it', () => {
  const history = createMemoryHistory({ initialEntries: ['/new'] })
  const here = staying(history)
  history.push('/new', { step: 2 } as never)
  expect(here()).toBe(true)
  history.push('/servers')
  expect(here()).toBe(false)
  history.back()
  expect(here()).toBe(false)
  expect(history.subscribers.size).toBe(0)
})

it('opens what was made for the one who waited', () => {
  const open = vi.fn()
  arrive(true, 'redis', open)
  expect(open).toHaveBeenCalled()
  expect(toast.success).not.toHaveBeenCalled()
})

it('leaves whoever went on where they are, and offers it', () => {
  const open = vi.fn()
  arrive(false, 'redis', open)
  expect(open).not.toHaveBeenCalled()
  const [text, options] = vi.mocked(toast.success).mock.calls[0]
  expect(text).toBe('redis created')
  const { label, onClick } = options!.action as { label: string; onClick: () => void }
  expect(label).toBe('Open')
  onClick()
  expect(open).toHaveBeenCalled()
})

it('says once what went wrong', () => {
  arrive(false, 'redis', vi.fn(), 'redis was created, but could not be deployed: the disk is full')
  expect(toast.error).toHaveBeenCalledTimes(1)
  expect(toast.success).not.toHaveBeenCalled()
})

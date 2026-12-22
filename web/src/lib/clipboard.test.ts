import { toast } from 'sonner'
import { afterEach, expect, test, vi } from 'vitest'
import { copyText } from './clipboard'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

test('says what was copied', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('navigator', { clipboard: { writeText } })
  expect(await copyText('GET /', 'Message')).toBe(true)
  expect(writeText).toHaveBeenCalledWith('GET /')
  expect(toast.success).toHaveBeenCalledExactlyOnceWith('Message copied', { action: undefined })
  expect(toast.error).not.toHaveBeenCalled()
})

test('says what to do with it next', async () => {
  vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn().mockResolvedValue(undefined) } })
  const action = { label: 'Set up an agent', onClick: vi.fn() }
  await copyText('Build me a shop', 'Prompt', { next: 'paste it into your AI agent', action })
  expect(toast.success).toHaveBeenCalledExactlyOnceWith('Prompt copied: paste it into your AI agent', { action })
})

test.each([
  ['refuses', { clipboard: { writeText: () => Promise.reject(new Error('NotAllowedError')) } }],
  ['offers no way to', {}],
])('says it could not copy when the browser %s', async (_why, navigator) => {
  vi.stubGlobal('navigator', navigator)
  expect(await copyText('GET /', 'Message')).toBe(false)
  expect(toast.success).not.toHaveBeenCalled()
  expect(toast.error).toHaveBeenCalledExactlyOnceWith('Could not copy')
})

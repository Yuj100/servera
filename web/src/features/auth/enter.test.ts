import { afterEach, expect, test, vi } from 'vitest'
import { forgetMe, queryClient } from '@/app/queryClient'
import { onUnauthorized } from '@/lib/api'
import { keys } from '@/lib/queries'
import { readMe } from './enter'

afterEach(() => {
  vi.unstubAllGlobals()
  queryClient.clear()
})

const answer = (status: number, body: unknown) => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })))

test('a browser that keeps no cookies is told so, and nobody is taken for signed in', async () => {
  onUnauthorized(async () => {
    forgetMe()
    return false
  })
  answer(401, { error: 'not signed in' })
  await expect(readMe(queryClient)).rejects.toThrow('Allow cookies for this address.')
  await vi.waitFor(() => expect(queryClient.getQueryState(keys.me)).toBeUndefined())
})

test('whoever asks while an earlier refusal is dealt with still gets the answer', async () => {
  vi.stubGlobal('fetch', () => new Promise((done) => setTimeout(() => done(new Response('{"user":{"email":"sam@acme.example"}}')), 20)))
  forgetMe()
  await expect(readMe(queryClient)).resolves.toMatchObject({ user: { email: 'sam@acme.example' } })
  expect(queryClient.getQueryData(keys.me)).toBeDefined()
})

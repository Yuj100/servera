import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { LAST_PROVIDER, signOut } from './signIn'

const kept = new Map<string, string>()
beforeEach(() => {
  kept.set(LAST_PROVIDER, 'okta')
  vi.stubGlobal('localStorage', { removeItem: (k: string) => kept.delete(k) })
})
afterEach(() => vi.unstubAllGlobals())

const answer = (status: number) => vi.stubGlobal('fetch', vi.fn(async () => new Response(status === 204 ? null : '{"error":"no"}', { status })))

test('signing out forgets the provider, also when the session had ended before', async () => {
  for (const status of [204, 401]) {
    kept.set(LAST_PROVIDER, 'okta')
    answer(status)
    await signOut()
    expect(kept.has(LAST_PROVIDER)).toBe(false)
  }
})

test('a refused sign-out is not taken for done', async () => {
  for (const status of [403, 500, 502]) {
    answer(status)
    await expect(signOut()).rejects.toMatchObject({ status })
    expect(kept.has(LAST_PROVIDER)).toBe(true)
  }
})

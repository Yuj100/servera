import { afterEach, expect, test, vi } from 'vitest'
import { api, onUnauthorized } from './api'
import { endSession, hasSessionEnded, isPageOpen, pageStands, resumeSession } from './session'

afterEach(() => {
  resumeSession()
  onUnauthorized(async () => false)
  vi.unstubAllGlobals()
})

/** Answers with 401 until somebody signs in. */
function server() {
  const at = { signedIn: false }
  const fetch = vi.fn(async (_url: string, _init?: RequestInit) => (at.signedIn ? new Response('{}') : new Response('{"error":"session expired"}', { status: 401 })))
  vi.stubGlobal('fetch', fetch)
  return { at, fetch }
}

test('what was asked for when the session ended goes on, as it was, after signing in again', async () => {
  const { at, fetch } = server()
  onUnauthorized(endSession)
  const saving = api.updateMe({ name: 'Sam' })
  await vi.waitFor(() => expect(hasSessionEnded()).toBe(true))
  expect(fetch).toHaveBeenCalledTimes(1)
  at.signedIn = true
  resumeSession()
  await expect(saving).resolves.toEqual({})
  expect(fetch.mock.calls[1]).toEqual(fetch.mock.calls[0])
  expect(hasSessionEnded()).toBe(false)
})

test('who is signed in is answered at once, also with nobody', async () => {
  server()
  onUnauthorized(endSession)
  await expect(api.me()).rejects.toMatchObject({ status: 401 })
  expect(hasSessionEnded()).toBe(true)
})

test('a page that is left takes what waits on it along', async () => {
  server()
  const gone = pageStands()
  onUnauthorized(endSession)
  const saving = api.updateMe({ name: 'Sam' })
  await vi.waitFor(() => expect(hasSessionEnded()).toBe(true))
  gone()
  await expect(saving).rejects.toMatchObject({ status: 401 })
  expect([isPageOpen(), hasSessionEnded()]).toEqual([false, false])
})

import { afterEach, expect, test, vi } from 'vitest'
import { api, ApiError, errorMessage, finalBackupFailure } from './api'

afterEach(() => {
  vi.unstubAllGlobals()
})

function answer(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })))
}

test('an error keeps the code the API sends next to its text', async () => {
  answer(409, { error: 'final backup failed, nothing was deleted: the database is not running', code: 'final_backup_failed' })
  const err = await api.deleteProject('p1', 'Shop').catch((e: unknown) => e)
  expect(err).toBeInstanceOf(ApiError)
  expect(err).toMatchObject({
    status: 409,
    code: 'final_backup_failed',
    message: 'final backup failed, nothing was deleted: the database is not running',
  })
})

test('an error without a code has none', async () => {
  answer(404, { error: 'not found' })
  const err = await api.deleteProject('p1', 'Shop').catch((e: unknown) => e)
  expect(err).toMatchObject({ status: 404, message: 'not found', code: undefined })
})

test('a failed final backup gives its cause; other errors give none', async () => {
  answer(409, { error: 'final backup failed, nothing was deleted: the database is not running', code: 'final_backup_failed' })
  expect(finalBackupFailure(await api.deleteService('s1', 'Postgres').catch((e: unknown) => e))).toBe('the database is not running')
  answer(409, { error: 'deployment is not running' })
  expect(finalBackupFailure(await api.deleteService('s1', 'Postgres').catch((e: unknown) => e))).toBeNull()
})

test('an error reads as a sentence; a field or a host keeps its spelling', () => {
  expect(errorMessage(new Error('the current password is not right'))).toBe('The current password is not right')
  expect(errorMessage(new Error('two-step sign-in is on'))).toBe('Two-step sign-in is on')
  expect(errorMessage(new Error('mountPath must be absolute'))).toBe('mountPath must be absolute')
  expect(errorMessage(new Error('api.example.com is taken'))).toBe('api.example.com is taken')
  expect(errorMessage(new Error('https://example.com does not answer'))).toBe('https://example.com does not answer')
  expect(errorMessage(undefined)).toBe('Servera could not do this')
})

test('a setting saved by somebody else in the meantime stays', async () => {
  let state = 1
  let settings: Record<string, unknown> = { deploy: { replicas: 1 } }
  let saves = 0
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init: { method: string; body?: string; headers: Record<string, string> }) => {
    if (init.method === 'PUT') {
      if (++saves === 1) [state, settings] = [2, { ...settings, backup: { retentionDays: 90 } }]
      if (init.headers['X-Servera-Settings'] !== String(state)) return new Response('{"error":"read them again"}', { status: 412 })
      settings = JSON.parse(init.body!)
    }
    return new Response(JSON.stringify(settings), { status: 200, headers: { 'X-Servera-Settings': String(state) } })
  }))
  await api.changeConfig('s1', 'e1', (now) => ({ ...now, deploy: { ...now.deploy, replicas: 3 } }))
  expect(settings).toEqual({ deploy: { replicas: 3 }, backup: { retentionDays: 90 } })
  expect(saves).toBe(2)
})

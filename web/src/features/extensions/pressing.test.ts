import { expect, test, vi } from 'vitest'
import { ApiError } from '@/lib/api'
import type { ExtensionPress, PressOrder } from '@/lib/extensions'
import { carryOut, newKey, NOT_TAKEN, UNKNOWN, type Line } from './pressing'

const order: PressOrder = { key: 'k1', page: 'home', action: 'resolve', seen: 's' }
const away = () => new ApiError(0, 'away')

/** A server that gives these answers in turn, an error being one. The clock only moves while something waits. */
function server(sends: Array<ExtensionPress | Error>, asks: Array<ExtensionPress | Error> = [], askTakes = 5000) {
  let clock = 0
  const next = (from: Array<ExtensionPress | Error>) => {
    const a = from.length > 1 ? from.shift()! : from[0]
    return a instanceof Error ? Promise.reject(a) : Promise.resolve(a)
  }
  const line = {
    send: vi.fn((_: PressOrder) => next(sends)),
    ask: vi.fn((_: string) => ((clock += askTakes), next(asks))),
    wait: vi.fn((ms: number) => ((clock += ms), Promise.resolve())),
    now: () => clock,
  } satisfies Line
  return line
}
const press = (state: ExtensionPress['state'], more: Partial<ExtensionPress> = {}): ExtensionPress => ({ id: 'p1', state, ...more })

test('waits until it is done and says what the extension said', async () => {
  const s = server([press('waiting')], [press('taken'), press('taken'), press('done', { say: 'Resolved', open: 'home' })])
  expect(await carryOut(order, s)).toEqual({ is: 'done', say: 'Resolved', open: 'home' })
  expect(s.ask.mock.calls).toEqual([['p1'], ['p1'], ['p1']])
})

test('sends an order nobody answered again, as the same press', async () => {
  const s = server([away(), new ApiError(502, 'away'), press('done')])
  expect(await carryOut(order, s)).toMatchObject({ is: 'done' })
  expect(s.send.mock.calls.map(([o]) => o.key)).toEqual(['k1', 'k1', 'k1'])
})

test('stops sending after a few times, and does not call that a failure of the extension', async () => {
  const s = server([away()])
  expect((await carryOut(order, s)).is).toBe('unsent')
  expect(s.send).toHaveBeenCalledTimes(4)
})

test('never sends again what was refused', async () => {
  const refused = (status: number, code?: string, body?: unknown) => server([new ApiError(status, 'the answer', code, body)])
  const changed = refused(409, 'changed')
  expect(await carryOut(order, changed)).toEqual({ is: 'changed' })
  expect(changed.send).toHaveBeenCalledTimes(1)
  expect(await carryOut(order, refused(422, undefined, { fields: { minutes: 'At least 5' } }))).toEqual({ is: 'failed', fields: { minutes: 'At least 5' }, say: undefined })
  expect(await carryOut(order, refused(403))).toMatchObject({ is: 'failed', say: 'The answer' })
})

test('says why it failed, at the fields where it is about them', async () => {
  expect(await carryOut(order, server([press('failed', { say: 'GitHub refused' })]))).toEqual({ is: 'failed', say: 'GitHub refused', fields: undefined })
  expect(await carryOut(order, server([press('failed', { fields: { title: 'Taken' } })]))).toEqual({ is: 'failed', say: undefined, fields: { title: 'Taken' } })
})

test('tells that nothing was done from that nobody knows', async () => {
  expect(await carryOut(order, server([press('not-taken')]))).toEqual({ is: 'failed', say: NOT_TAKEN })
  expect(await carryOut(order, server([press('unknown')]))).toEqual({ is: 'unknown', say: UNKNOWN })
  // A word of a newer server is not taken for a success.
  expect(await carryOut(order, server([press('postponed' as 'unknown')]))).toEqual({ is: 'unknown', say: UNKNOWN })
})

test('outlives a restart of Servera, but not forever', async () => {
  expect(await carryOut(order, server([press('taken')], [away(), away(), press('done')]))).toMatchObject({ is: 'done' })
  expect(await carryOut(order, server([press('taken')], [away()]))).toEqual({ is: 'unknown', say: UNKNOWN })
  expect(await carryOut(order, server([press('taken')], [new ApiError(404, 'gone')]))).toEqual({ is: 'unknown', say: UNKNOWN })
})

test('does not ask in a circle when it is answered at once', async () => {
  const s = server([press('taken')], [press('taken'), press('taken'), press('done')], 0)
  await carryOut(order, s)
  expect(s.wait.mock.calls).toEqual([[1000], [1000]])
})

test('makes a key where the browser has no randomUUID', () => {
  vi.stubGlobal('crypto', { getRandomValues: (b: Uint8Array) => b.fill(255) })
  expect(newKey()).toBe('ffffffff-ffff-4fff-bfff-ffffffffffff')
  vi.unstubAllGlobals()
})

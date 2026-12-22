import { expect, test } from 'vitest'
import type { FunctionCall } from '@/lib/types'
import { asked, inPlace } from './requests'

const call = (method: string, path: string, status: number, at: number, durationMs = 5): FunctionCall => ({ method, path, status, at, durationMs, instance: 0 })

test('each place once per outcome, as it went the last time', () => {
  const list = asked([call('POST', '/events', 201, 9), call('POST', '/events', 200, 8), call('POST', '/events', 500, 7), call('GET', '/search?q=b', 200, 6), call('GET', '/search?q=a', 200, 5), call('GET', '/x', 404, 4), call('GET', '/x', 401, 3)])
  expect(list.map((a) => [a.key, a.at])).toEqual([
    ['POST /events ok', 9],
    ['POST /events 500', 7],
    ['GET /search ok', 6],
    ['GET /x 404', 4],
    ['GET /x 401', 3],
  ])
  expect(list[2].path).toBe('/search?q=b')
})

test('what is trouble', () => {
  expect(asked([call('GET', '/a', 500, 3), call('GET', '/b', 0, 2, 30_000), call('GET', '/c', 422, 1)]).map((a) => a.note)).toEqual(['Answered 500', 'No answer after 30 s', undefined])
})

test('a row stays in its place when it is asked again, and a new one comes on top', () => {
  const first = inPlace(asked([call('GET', '/a', 200, 2), call('GET', '/b', 200, 1)]), [])
  expect(first.rows.map((a) => a.place)).toEqual(['/a', '/b'])
  const again = inPlace(asked([call('GET', '/b', 200, 3), call('GET', '/a', 200, 2)]), first.order)
  expect(again.rows.map((a) => a.place)).toEqual(['/a', '/b'])
  expect(again.order).toBe(first.order)
  const more = inPlace(asked([call('GET', '/c', 200, 4), call('GET', '/b', 200, 3), call('GET', '/a', 200, 2)]), again.order)
  expect(more.rows.map((a) => a.place)).toEqual(['/c', '/a', '/b'])
})

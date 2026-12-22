import { expect, test } from 'vitest'
import type { Canvas, EnvironmentChanges } from '@/lib/types'
import { usersOf } from './restored'

const service = (id: string, over = {}) => ({ service: { id, name: id, ...over } })
const map = (...connections: Array<[string, string]>) =>
  ({
    services: [service('old'), service('new', { restoredFrom: 'old' }), service('standby', { standbyOf: 'old' }), service('web'), service('worker')],
    connections: connections.map(([from, to]) => ({ from, to, keys: ['DATABASE_URL'] })),
  }) as unknown as Canvas
const changed = (id: string, key: string) => [{ service: { id }, changes: { variables: [{ key, change: 'edited' }], shared: [] } }] as unknown as EnvironmentChanges['services']

test('those that use the other one, without its standby and what was restored from it', () => {
  const { other, using, waiting } = usersOf(map(['web', 'old'], ['standby', 'old'], ['new', 'old']), 'new', 'old')
  expect([other?.id, using.map((s) => s.id), waiting]).toEqual(['old', ['web'], []])
})

test('those that will use this one, until they are deployed', () => {
  const m = map(['web', 'new'], ['worker', 'new'])
  const waiting = (c?: EnvironmentChanges['services']) => usersOf(m, 'new', 'old', c).waiting.map((s) => s.id)
  expect(waiting(changed('web', 'DATABASE_URL'))).toEqual(['web'])
  // Another of its changes says nothing about the database.
  expect(waiting(changed('web', 'PORT'))).toEqual([])
  expect(waiting()).toEqual([])
})

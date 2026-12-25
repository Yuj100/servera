import { afterEach, expect, test, vi } from 'vitest'
import { readVisits, visitOf, withVisit, type Visit } from './visits'

afterEach(() => vi.unstubAllGlobals())

test('knows what an address opens', () => {
  expect(visitOf('/')).toBeUndefined()
  expect(visitOf('/servers')).toBeUndefined()
  expect(visitOf('/new')).toBeUndefined()
  expect(visitOf('/servers/n1')).toEqual({ kind: 'server', id: 'n1' })
  expect(visitOf('/settings/backups')).toEqual({ kind: 'pane', id: 'backups' })
  expect(visitOf('/settings/extensions/x1/error.e1')).toEqual({ kind: 'extension', id: 'x1' })
  expect(visitOf('/settings/extensions/install')).toEqual({ kind: 'pane', id: 'extensions' })
  expect(visitOf('/projects/p1')).toEqual({ kind: 'project', id: 'p1' })
  expect(visitOf('/projects/p1/logs', { env: 'e2' })).toEqual({ kind: 'project', id: 'p1', env: 'e2' })
  expect(visitOf('/projects/p1', { service: 's1' })).toEqual({ kind: 'service', id: 's1', project: 'p1' })
  expect(visitOf('/projects/p1', { volume: 'v1', env: 'e2' })).toEqual({ kind: 'volume', id: 'v1', project: 'p1', env: 'e2' })
})

test('keeps the newest first, each once, and not without end', () => {
  const v = (id: string, env?: string): Visit => ({ kind: 'service', id, project: 'p', ...(env ? { env } : {}) })
  expect(withVisit([v('a'), v('b')], v('b')).map((x) => x.id)).toEqual(['b', 'a'])
  // The same service in another environment is another place.
  expect(withVisit([v('a')], v('a', 'staging'))).toHaveLength(2)
  let list: Visit[] = []
  for (let i = 0; i < 60; i++) list = withVisit(list, v(String(i)))
  expect([list.length, list[0].id]).toEqual([24, '59'])
})

test('reads nothing from what it did not write', () => {
  const kept = (text: string | null) => vi.stubGlobal('localStorage', { getItem: () => text })
  kept(null)
  expect(readVisits()).toEqual([])
  kept('{"kind":"project"}')
  expect(readVisits()).toEqual([])
  kept('[1, null, {"kind":"project","id":"p1"}]')
  expect(readVisits()).toEqual([{ kind: 'project', id: 'p1' }])
  kept('not json')
  expect(readVisits()).toEqual([])
})

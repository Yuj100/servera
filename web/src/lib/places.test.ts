import { expect, test } from 'vitest'
import { openPlace, projectGroup, projectPane, servicePlaces, serviceTab, settingsPane, volumePlaces } from './places'

test('old addresses lead to where things are now', () => {
  expect(settingsPane('github')).toBe('sources')
  expect(settingsPane('audit')).toBe('activity')
  expect(settingsPane('tokens')).toBe('agents')
  expect(settingsPane('backups')).toBe('backups')
  expect(settingsPane(undefined)).toBe('you')
  expect(settingsPane('nonsense')).toBe('you')
  expect(projectPane('variables')).toBe('variables')
  expect(projectPane('webhooks')).toBe('general')
  expect(projectGroup('previews')).toBe('environments')
  expect(projectGroup('access')).toBe('tokens')
  expect(projectGroup('danger')).toBeUndefined()
  expect(serviceTab('database')).toBe('data')
  expect(serviceTab('metrics')).toBe('overview')
  expect(serviceTab('bucket')).toBe('overview')
  expect(serviceTab('logs')).toBe('logs')
  expect(serviceTab('nonsense')).toBeUndefined()
})

test('whoever only looks is not led to a refusal', () => {
  const ids = (kind: string, reads: boolean) => servicePlaces({ kind }, false, reads).map((p) => p.id)
  expect(ids('app', true)).toEqual(['overview', 'deployments', 'logs', 'variables', 'settings'])
  expect(ids('app', false)).toEqual(['overview', 'deployments', 'logs', 'settings'])
  expect(ids('database', true)).toContain('data')
  expect(ids('database', false)).toEqual(['overview', 'backups', 'logs', 'settings'])
})

test('a volume of a database has nothing to set', () => {
  expect(volumePlaces(true).map((p) => p.id)).toEqual(['overview'])
  expect(openPlace(volumePlaces(true), 'settings')).toBe('overview')
  expect(volumePlaces(false).map((p) => p.id)).toEqual(['overview', 'backups', 'settings'])
})

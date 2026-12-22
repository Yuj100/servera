import { expect, test } from 'vitest'
import { projectPane, serviceTab, settingsPane } from './places'

test('old addresses lead to where things are now', () => {
  expect(settingsPane('github')).toBe('sources')
  expect(settingsPane('audit')).toBe('activity')
  expect(settingsPane('tokens')).toBe('agents')
  expect(settingsPane('backups')).toBe('backups')
  expect(settingsPane(undefined)).toBe('you')
  expect(settingsPane('nonsense')).toBe('you')
  expect(projectPane('previews')).toBe('environments')
  expect(projectPane('danger')).toBe('general')
  expect(serviceTab('database')).toBe('data')
  expect(serviceTab('metrics')).toBe('overview')
  expect(serviceTab('bucket')).toBe('overview')
  expect(serviceTab('logs')).toBe('logs')
  expect(serviceTab('nonsense')).toBeUndefined()
})

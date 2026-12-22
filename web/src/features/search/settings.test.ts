import { expect, test } from 'vitest'
import { settingLabel } from '@/lib/changes'
import { PROJECT_PANES, SERVICE_TABS, SETTINGS_PANES } from '@/lib/places'
import { INSTALLATION, mayOpen, PLACE_WORDS, PROJECT, SERVICE, type Kind } from './settings'

const pane = (all: Record<string, Array<{ name: string; words: string }>>, word: string) =>
  Object.entries(all).flatMap(([p, entries]) => (entries.some((e) => `${e.name} ${e.words}`.toLowerCase().includes(word)) ? [p] : []))
const section = (word: string, k: Kind) =>
  [...new Set(SERVICE.filter((s) => s.fits(k) && ` ${s.name} ${s.words}`.toLowerCase().includes(` ${word}`)).map((s) => s.section))]

const web: Kind = { kind: 'app', template: '', source: 'repo' }
const image: Kind = { kind: 'app', template: '', source: 'image' }
const code: Kind = { kind: 'app', template: '', source: 'code' }
const postgres: Kind = { kind: 'database', template: 'postgres', source: 'image' }
const bucket: Kind = { kind: 'bucket', template: 'bucket', source: '' }

test('knows every pane and every place there is', () => {
  // Tokens have no pane of their own: they are with the agents that use them.
  expect(Object.keys(INSTALLATION).sort()).toEqual(SETTINGS_PANES.filter((p) => String(p) !== 'tokens').sort())
  expect(Object.keys(PROJECT).sort()).toEqual([...PROJECT_PANES].sort())
  expect(Object.keys(PLACE_WORDS).sort()).toEqual([...SERVICE_TABS].sort())
})

test('leads from the words people use to the pane it is in', () => {
  expect(pane(INSTALLATION, '2fa')).toEqual(['you'])
  expect(pane(INSTALLATION, 'smtp')).toEqual(['notifications'])
  expect(pane(INSTALLATION, 'sftp')).toEqual(['backups'])
  expect(pane(INSTALLATION, 'gitlab')).toEqual(['sources'])
  expect(pane(INSTALLATION, 'saml')).toEqual(['sign-in'])
  expect(pane(INSTALLATION, 'audit')).toEqual(['activity'])
  expect(pane(PROJECT, 'webhook')).toEqual(['webhooks'])
  expect(pane(INSTALLATION, 'api key')).toEqual(['agents'])
  expect(section('dockerfile', web)).toEqual(['source'])
  expect(section('domain', web)).toEqual(['networking'])
  expect(section('ram', web)).toEqual(['scale'])
  expect(section('pgvector', postgres)).toEqual(['database'])
})

test('offers a service only the settings it has', () => {
  expect(section('dockerfile', image)).toEqual([])
  expect(section('replicas', postgres)).toEqual([])
  expect(section('bun', code)).toEqual(['source'])
  expect(section('failover', { ...postgres, template: 'mysql' })).toEqual([])
  // A standby's password and backups are its database's.
  expect(section('password', { ...postgres, standby: true })).toEqual([])
  expect(SERVICE.filter((s) => s.fits(bucket)).map((s) => s.name)).toEqual(['Name', 'Browser access (CORS)', 'Keys'])
  // A function starts its code itself, and nothing that runs on a schedule keeps running.
  expect(section('entrypoint', code)).toEqual([])
  expect(section('entrypoint', postgres)).toEqual(['deploy'])
  expect(section('crash', { ...image, cron: true })).toEqual([])
  expect(section('sigterm', { ...image, cron: true })).toEqual([])
})

test('names a setting as every change of it is named, and leads to its own row', () => {
  const draining = SERVICE.find((s) => s.target === 'deploy.drainSeconds')
  expect(draining).toMatchObject({ name: settingLabel('deploy.drainSeconds'), section: 'deploy' })
  expect(SERVICE.filter((s) => s.name === s.target)).toEqual([])
})

test('shows the installation’s panes to those who may open them', () => {
  const panes = (r: Parameters<typeof mayOpen>[1]) => SETTINGS_PANES.filter((p) => INSTALLATION[p] && mayOpen(p, r))
  expect(panes({ admin: false, role: 'viewer' })).toEqual(['you', 'people', 'agents'])
  expect(panes({ admin: false, role: 'member' })).toEqual(['you', 'sources', 'people', 'agents'])
  expect(panes({ admin: false, role: 'owner' })).toEqual(['you', 'sources', 'people', 'agents', 'activity'])
  expect(panes({ admin: true, role: 'owner' }).length).toBe(Object.keys(INSTALLATION).length)
})

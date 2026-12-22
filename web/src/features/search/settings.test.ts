import { expect, test } from 'vitest'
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
  expect(Object.keys(INSTALLATION).sort()).toEqual([...SETTINGS_PANES].sort())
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
  expect(section('dockerfile', web)).toEqual(['build'])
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
  expect(SERVICE.filter((s) => s.fits(bucket)).map((s) => s.name)).toEqual(['Name'])
})

test('shows the installation’s panes to those who may open them', () => {
  const panes = (r: Parameters<typeof mayOpen>[1]) => SETTINGS_PANES.filter((p) => mayOpen(p, r))
  expect(panes({ admin: false, role: 'viewer' })).toEqual(['you', 'people', 'tokens', 'agents'])
  expect(panes({ admin: false, role: 'member' })).toEqual(['you', 'sources', 'people', 'tokens', 'agents'])
  expect(panes({ admin: false, role: 'owner' })).toEqual(['you', 'sources', 'people', 'tokens', 'agents', 'activity'])
  expect(panes({ admin: true, role: 'owner' })).toEqual([...SETTINGS_PANES])
})

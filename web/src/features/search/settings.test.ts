import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { expect, test } from 'vitest'
import { settingLabel } from '@/lib/changes'
import { PROJECT_PANES, SERVICE_TABS, SETTINGS_PANES } from '@/lib/places'
import { INSTALLATION, mayDo, mayOpen, PLACE_WORDS, PROJECT, SERVICE, VOLUME, VOLUME_BACKUPS, type Kind } from './settings'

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
  expect(pane(PROJECT, 'webhook')).toEqual(['general'])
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
  // Not before there is a build server to build on.
  expect([section('build server', web), section('build server', { ...web, buildServer: true }), section('build server', { ...image, buildServer: true })]).toEqual([[], ['source'], []])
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

test('offers what only an admin or an owner can do to them alone', () => {
  const inPeople = (role: 'owner' | 'admin' | 'member') => INSTALLATION.people!.filter((e) => mayDo(e, { role })).map((e) => e.name)
  expect(inPeople('owner')).toContain('Delete Workspace…')
  expect(inPeople('admin')).not.toContain('Delete Workspace…')
  expect(inPeople('member')).toEqual(['People', 'Members'])
  expect(PROJECT.general.filter((e) => !e.at && mayDo(e, { role: 'viewer' }))).toEqual([])
  const you = (twoStep: boolean) => INSTALLATION.you!.filter((e) => mayDo(e, { twoStep })).map((e) => e.name)
  expect(you(true)).toContain('Recovery codes')
  expect(you(false)).not.toContain('Recovery codes')
  expect(INSTALLATION.you!.filter((e) => mayDo(e, { passkeys: true })).map((e) => e.name)).toContain('Passkeys')
  expect(you(true)).not.toContain('Passkeys')
})

test('calls everything what its own page calls it', () => {
  const src = join(import.meta.dirname, '../..')
  const pages = ['features', 'lib']
    .flatMap((dir) => readdirSync(join(src, dir), { recursive: true, encoding: 'utf8' }).map((file) => join(src, dir, file)))
    .filter((file) => /\.tsx?$/.test(file) && !/[/\\]search[/\\]|\.test\./.test(file))
    .map((file) => readFileSync(file, 'utf8'))
    .join('\n')
  // A row that has a person's, a project's or a workspace's own name in it is called by what it is.
  const itsOwn = ['Name and picture', 'Email', 'Where you are signed in', 'Git servers', 'Members', 'SCIM', 'Project name', 'Project icon', 'Move to workspace', 'Connection']
  const all = [...Object.values(INSTALLATION).flat(), ...Object.values(PROJECT).flat(), ...SERVICE, ...VOLUME, ...VOLUME_BACKUPS].map((e) => e.name)
  // Written as a word of the code, or as what stands on its own line between two tags.
  const written = (name: string) => [`'${name}`, `"${name}`, `>${name}<`].some((text) => pages.includes(text)) || pages.split('\n').some((line) => line.trim() === name)
  expect([...new Set(all)].filter((name) => !itsOwn.includes(name) && !written(name))).toEqual([])
})

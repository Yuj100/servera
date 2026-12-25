import { expect, test } from 'vitest'
import { ApiError } from '@/lib/api'
import type { ExtensionSetting } from '@/lib/extensions'
import { asksForProjects, changedPreview, changesOf, filledGroups, groupsOf, leavingWords, settingsIn, wants, wrongSettings, versionLine } from './settings'

const setting = (name: string, more: Partial<ExtensionSetting> = {}): ExtensionSetting => ({ name, label: name, secret: false, required: true, set: false, ...more })
const token = setting('TOKEN', { secret: true, set: true })
const region = setting('REGION', { value: 'fsn1', set: true })

test('wants what is required and not there, and never a secret that is set', () => {
  expect(wants(setting('A'), {})).toBe('Required')
  expect(wants(setting('A', { required: false }), {})).toBe(false)
  expect([wants(token, {}), wants(token, { TOKEN: '' }), wants(region, {})]).toEqual([false, false, false])
  expect(wants(region, { REGION: ' ' })).toBe('Required')
})

test('sends only what was changed', () => {
  expect(changesOf([token, region], {})).toEqual({})
  expect(changesOf([token, region], { TOKEN: '', REGION: 'fsn1' })).toEqual({})
  expect(changesOf([token, region], { TOKEN: 'new', REGION: '' })).toEqual({ TOKEN: 'new', REGION: '' })
})

test('sends the settings of the groups that are there, and empties one that was taken out', () => {
  const had = [setting('A_KEY', { group: 'A', secret: true, set: true, required: false }), setting('B_ID', { group: 'B', required: false }), setting('B_KEY', { group: 'B', secret: true, required: false })]
  expect([groupsOf(had), filledGroups(had)]).toEqual([['A', 'B'], ['A']])
  expect(settingsIn(had, 'B').map((s) => wants(s, { B_ID: 'x' }))).toEqual([false, 'Required'])
  expect(changesOf(had, { B_ID: 'x' }, ['A'])).toEqual({})
  expect(changesOf(had, { B_ID: 'x', B_KEY: 'y' }, ['B'])).toEqual({ A_KEY: '', B_ID: 'x', B_KEY: 'y' })
})

test('reads what a refusal brings along', () => {
  const preview = { consent: 'c2' }
  expect(changedPreview(new ApiError(409, '', 'changed', { preview }))).toBe(preview)
  expect(changedPreview(new ApiError(409, '', 'changed', {}))).toBe(true)
  expect(changedPreview(new ApiError(409, '', 'exists'))).toBeUndefined()
  expect(wrongSettings(new ApiError(422, '', undefined, { fields: { TOKEN: 'Refused' } }))).toEqual({ TOKEN: 'Refused' })
  expect(wrongSettings(new ApiError(422, '', undefined, { fields: {} }))).toBeUndefined()
})

test('chooses projects only for one that asks for something in them', () => {
  const grant = (permission: string, projects: boolean) => ({ permission, projects, title: '', note: '' })
  expect(asksForProjects({ permissions: [grant('needs', false)] })).toBe(false)
  expect(asksForProjects({ permissions: [grant('needs', false), grant('logs', true)] })).toBe(true)
})

test('says where a version is from', () => {
  expect(versionLine({ version: '1.4.0', standing: { reviewed: false, from: 'github.com/someone/lamp' } })).toBe('Version 1.4.0, from github.com/someone/lamp')
  expect(versionLine({ version: '1.4.0', standing: { reviewed: false, from: '' } })).toBe('Version 1.4.0, in development')
})

test('says of one that leaves and does not run when it was heard from', () => {
  const now = Date.parse('2026-12-25T12:05:00Z')
  expect(leavingWords({ answers: true, heardAt: '2026-12-25T12:04:50Z' }, now)).toBe('taking back what it made')
  expect(leavingWords({ answers: false, heardAt: '2026-12-25T12:02:00Z' }, now)).toBe('last heard from 3 min ago')
})

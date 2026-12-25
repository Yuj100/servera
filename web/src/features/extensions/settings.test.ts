import { expect, test } from 'vitest'
import { ApiError } from '@/lib/api'
import type { ExtensionSetting } from '@/lib/extensions'
import { changedPreview, changesOf, wants, wrongSettings } from './settings'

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

test('reads what a refusal brings along', () => {
  const preview = { consent: 'c2' }
  expect(changedPreview(new ApiError(409, '', 'changed', { preview }))).toBe(preview)
  expect(changedPreview(new ApiError(409, '', 'changed', {}))).toBe(true)
  expect(changedPreview(new ApiError(409, '', 'exists'))).toBeUndefined()
  expect(wrongSettings(new ApiError(422, '', undefined, { fields: { TOKEN: 'Refused' } }))).toEqual({ TOKEN: 'Refused' })
  expect(wrongSettings(new ApiError(422, '', undefined, { fields: {} }))).toBeUndefined()
})

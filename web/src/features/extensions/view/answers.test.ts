import { expect, test } from 'vitest'
import type { ViewField } from '@/lib/extensions'
import { draftOf, inputOf, wrongWith } from './answers'

const field = (kind: string, more: Partial<ViewField> = {}): ViewField => ({ id: kind, kind, label: kind, ...more })

test('starts with what the extension proposes', () => {
  const fields = [field('text'), field('number', { value: 30 }), field('switch', { value: true }), field('choice', { value: 'b' })]
  expect(draftOf(fields)).toEqual({ text: '', number: '30', switch: true, choice: 'b' })
  expect(draftOf([field('switch')])).toEqual({ switch: false })
})

test('sends every answer as its kind, and nothing where nothing was said', () => {
  const fields = [field('text'), field('number'), field('switch'), field('lines')]
  expect(inputOf(fields, { text: ' api ', number: '2,5', switch: false, lines: ' ' })).toEqual({ text: ' api ', number: 2.5, switch: false, lines: null })
})

test('says what is wrong in the words of the server', () => {
  const minutes = field('number', { least: 5, most: 240 })
  expect(['4', '5', '241', 'soon', ''].map((v) => wrongWith(minutes, v))).toEqual(['At least 5', undefined, 'At most 240', 'Must be a number', undefined])
  expect(wrongWith(field('text', { required: true }), ' ')).toBe('Required')
  expect(wrongWith(field('text', { max: 3 }), 'four')).toBe('At most 3 letters')
  expect(wrongWith(field('text', { max: 1 }), '\u{1F319}')).toBeUndefined()
  expect(wrongWith(field('choice', { options: [{ value: 'a', label: 'A' }] }), 'b')).toBe('Choose one of the list')
  // A kind of a newer server is asked as text, and the server says what it thinks of it.
  expect(wrongWith(field('moon'), 'full')).toBeUndefined()
})

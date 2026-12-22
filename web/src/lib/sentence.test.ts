import { expect, test } from 'vitest'
import { sentence } from './sentence'

test('a message begins with a capital, a name does not change', () => {
  expect(['the name is taken', 'no GitHub App is connected', 'two-step sign-in is off', 'name is required'].map(sentence)).toEqual([
    'The name is taken',
    'No GitHub App is connected',
    'Two-step sign-in is off',
    'Name is required',
  ])
  const names = ['api.acme.dev does not resolve yet', 'web is a database', 'notes has no volume', 'source.repo is required', '']
  expect(names.map(sentence)).toEqual(names)
})

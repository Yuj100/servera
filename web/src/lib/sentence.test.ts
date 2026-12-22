import { expect, test } from 'vitest'
import { sentence } from './sentence'

test('a message begins with a capital, a name does not change', () => {
  expect(['the name is taken', 'no GitHub App is connected', 'two-step sign-in is off', 'name is required'].map(sentence)).toEqual([
    'The name is taken',
    'No GitHub App is connected',
    'Two-step sign-in is off',
    'Name is required',
  ])
  const names = ['api.acme.dev does not resolve yet', 'a.acme.dev does not resolve yet', 'the-shop is taken', 'web is a database', 'notes has no volume', 'source.repo is required', '']
  expect(names.map(sentence)).toEqual(names)
})

test('an apostrophe is written as in the rest of the dashboard, a quote stays', () => {
  expect(sentence("the agent on Servera's own server is too old")).toBe('The agent on Servera’s own server is too old')
  expect(sentence("no key 'DATABASE_URL' in the servers' file")).toBe("No key 'DATABASE_URL' in the servers' file")
})

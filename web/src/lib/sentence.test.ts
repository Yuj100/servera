import { readdirSync, readFileSync } from 'node:fs'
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

test('every message of the API begins with a word known here, or with the name of a field', () => {
  const dir = new URL('../../../internal/server/', import.meta.url)
  const said = /(?:writeError\(w, [\w.]+, |(?:validationError|conflictError)\{(?:errors\.New|fmt\.Errorf)\()"([a-z][^"]*)"/g
  const small = readdirSync(dir)
    .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
    .flatMap((f) => [...readFileSync(new URL(f, dir), 'utf8').matchAll(said)].map((m) => m[1]))
    .filter((text) => sentence(text) === text.replace(/(?<=\p{L})'(?=\p{L})/gu, '’'))
  // Fields as the API writes them, and words that services are called by as well.
  expect(small.filter((text) => !/^[a-z]+([A-Z.]|Id\b)/.test(text) && !/^(data|database|psql)\b/.test(text))).toEqual([])
})

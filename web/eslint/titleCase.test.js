import { RuleTester } from 'eslint'
import { describe, expect, it } from 'vitest'
import { lowWord, titleCase } from './titleCase.js'

RuleTester.describe = describe
RuleTester.it = it

const tester = new RuleTester({ languageOptions: { parserOptions: { ecmaFeatures: { jsx: true } } } })

tester.run('title-case', titleCase, {
  valid: [
    '<ConfirmDialog title="Turn Off Point-in-Time Recovery?" />',
    '<DialogContent title={`Move ${name} to ${to.name}?`} />',
    '<DialogContent title={`Copy${where ? `${where}’s` : " the"} Data a Last Time`} />',
    '<DialogContent title={naming === "new" ? "Add File" : `Rename ${name}`} />',
    // Only the titles of dialogs: a row's is a sentence.
    '<Row title="Point-in-time recovery" />',
  ],
  invalid: [
    { code: '<ConfirmDialog title="Delete this document?" />', errors: [{ messageId: 'low', data: { word: 'this' } }] },
    { code: '<ConfirmDialog title={`Is ${name} really off?`} />', errors: [{ messageId: 'low', data: { word: 'really' } }] },
    { code: '<DialogContent title={<span>Workspaces for {name} and others</span>} />', errors: [{ messageId: 'low', data: { word: 'others' } }] },
  ],
})

describe('lowWord', () => {
  it('lets small words and what belongs to a name be', () => {
    expect(['What’s New in', '*.apps.acme.example', '’s Data', 'Connect iPhone or Mac'].map((t) => lowWord(t))).toEqual([undefined, undefined, undefined, undefined])
  })
})

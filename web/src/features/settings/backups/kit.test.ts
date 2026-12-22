import { expect, test } from 'vitest'
import { kitText } from './kit'

const key = { identity: 'AGE-SECRET-KEY-1TEST', recipient: 'age1test' }

test('the kit has the key, where the copies are, and what else is needed', () => {
  const text = kitText({ key, target: { type: 'sftp', recipient: 'age1test', prefix: 'servera', sftp: { host: 'u1.your-storagebox.de', port: 23, user: 'u1', password: 'never-in-a-file' } }, host: 'servera.example.com', now: new Date(Date.UTC(2026, 11, 22)) })
  expect(text).toContain('servera.example.com · made 2026-12-22')
  expect(text).toContain('\nAGE-SECRET-KEY-1TEST\n')
  expect(text).toContain('Hetzner Storage Box, u1@u1.your-storagebox.de/servera')
  expect(text).toContain('SERVERA_SECRET_KEY')
  expect(text).not.toContain('never-in-a-file')
})

test('without a storage it says so', () => {
  expect(kitText({ key, target: null, host: 'h' })).toContain('Nowhere yet.')
})

import { expect, it } from 'vitest'
import { securityFor, stillSends } from './smtp'

it('encrypts from the start on 465, and once asked on the others', () => {
  expect(securityFor('465')).toBe('tls')
  expect(securityFor(' 465 ')).toBe('tls')
  expect(securityFor('587')).toBe('starttls')
  expect(securityFor('')).toBe('starttls')
})

it('names the channels that an email server cannot be taken from', () => {
  const email = (name: string) => ({ kind: 'email' as const, name })
  expect(stillSends([{ kind: 'slack', name: 'ops' }])).toBeUndefined()
  expect(stillSends([{ kind: 'slack', name: 'ops' }, email('On call')])).toBe('On call sends its emails through it. Delete that channel first.')
  expect(stillSends([email('On call'), email('Alex')])).toBe('On call and Alex send their emails through it. Delete those channels first.')
})

import { expect, it } from 'vitest'
import { securityFor } from './smtp'

it('encrypts from the start on 465, and once asked on the others', () => {
  expect(securityFor('465')).toBe('tls')
  expect(securityFor(' 465 ')).toBe('tls')
  expect(securityFor('587')).toBe('starttls')
  expect(securityFor('')).toBe('starttls')
})

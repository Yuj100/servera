import { expect, test } from 'vitest'
import { ApiError } from './api'
import { isAway, whyUnread } from './away'

test('only silence counts as away', () => {
  expect([0, 502, 503, 504].every((status) => isAway(new ApiError(status, '')))).toBe(true)
  expect(isAway(new ApiError(500, 'the database did not answer in time'))).toBe(false)
  expect(isAway(new Error('Cannot read properties of undefined'))).toBe(false)
})

test('a line says why: that nobody answered, or what the answer says', () => {
  expect(whyUnread(new ApiError(502, 'Request failed (502)'))).toBe('Servera did not answer')
  expect(whyUnread(new ApiError(403, 'You do not have permission for this action'))).toBe('You do not have permission for this action')
})

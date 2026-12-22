import { expect, test } from 'vitest'
import { conditionWord, conditions, sameValue, withFilter } from './filters'

test('offers the likeliest condition first', () => {
  expect(conditions('text')[0]).toBe('contains')
  expect(conditions('number')[0]).toBe('eq')
  expect(conditions('time')[0]).toBe('gt')
  expect(conditions('binary')).toEqual(['null', 'notnull'])
  expect(conditionWord('gt', 'time')).toBe('is after')
  expect(conditionWord('gt', 'number')).toBe('is more than')
})

test('keeps one condition of a kind for each column', () => {
  const paid = { c: 'status', op: 'eq', v: 'paid' } as const
  const open = { c: 'status', op: 'eq', v: 'open' } as const
  const large = { c: 'total', op: 'gt', v: '100' } as const
  expect(withFilter([paid], open)).toEqual([open])
  expect(withFilter([paid], large)).toEqual([paid, large])
  expect(withFilter([paid, large], { c: 'total', op: 'lt', v: '500' })).toHaveLength(3)
  expect(withFilter([paid, large], open, 1)).toEqual([paid, open])
})

test('looks for rows with the same value, NULL included', () => {
  expect(sameValue('email', null)).toEqual({ c: 'email', op: 'null' })
  expect(sameValue('email', '')).toEqual({ c: 'email', op: 'eq', v: '' })
})

import { expect, test } from 'vitest'
import { middleBefore } from './cutRow'

const rows = [60, 60, 84, 60].map((height, i, all) => ({ height, top: 6 + all.slice(0, i).reduce((a, b) => a + b, 0) }))

test('the list ends in the middle of a row, whatever the heights are', () => {
  expect(middleBefore(rows, 300)).toBe(240)
  expect(middleBefore(rows, 210)).toBe(168)
  expect(middleBefore(rows, 126)).toBe(96)
})

test('no room for half a row leaves the list as it is', () => {
  expect(middleBefore(rows, 20)).toBeUndefined()
})

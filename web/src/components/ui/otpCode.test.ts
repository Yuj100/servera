import { expect, test } from 'vitest'
import { otpCode } from './otpCode'

test.each([
  ['digits only', '12 34-5a6', { length: 6 }, '123456'],
  ['as a terminal shows it', 'bcdf-ghjk', { length: 8, letters: true }, 'BCDFGHJK'],
  ['no longer than it is', '1234567', { length: 6 }, '123456'],
  ['a letter after a refused code begins a new one', 'BBBBBBBBc', { length: 8, letters: true, refused: true }, 'C'],
  ['a whole one pasted after it replaces it', 'BBBBBBBBbcdf-ghjk', { length: 8, letters: true, refused: true }, 'BCDFGHJK'],
  ['a refused one can be mended from its end', 'BBBBBBB', { length: 8, letters: true, refused: true }, 'BBBBBBB'],
])('%s', (_what, typed, how, code) => {
  expect(otpCode(typed, how)).toBe(code)
})

import { describe, expect, it } from 'vitest'
import { tabStop } from './arrows'

describe('tabStop', () => {
  const values = ['a', 'b', 'c']
  it('is the chosen one', () => {
    expect(values.map((v) => tabStop(values, 'b', v))).toEqual([-1, 0, -1])
  })
  it('is the first while none is chosen, or one that is not there', () => {
    expect(values.map((v) => tabStop(values, undefined, v))).toEqual([0, -1, -1])
    expect(values.map((v) => tabStop(values, 'some', v))).toEqual([0, -1, -1])
  })
})

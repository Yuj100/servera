import { describe, expect, it } from 'vitest'
import { instances } from './instances'

describe('instances', () => {
  it('says how many there can be', () => {
    expect(instances({ minInstances: 0 })).toBe('Up to 3')
    expect(instances({ minInstances: 0, maxInstances: 5 })).toBe('Up to 5')
    expect(instances({ minInstances: 1, maxInstances: 3 })).toBe('1 to 3')
  })
  it('says one number where there is no choice', () => {
    expect(instances({ minInstances: 2, maxInstances: 2 })).toBe('2')
    expect(instances({ minInstances: 4 })).toBe('4')
  })
})

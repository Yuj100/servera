import { describe, expect, it } from 'vitest'
import { isInProgress, moveProgress } from './status'

describe('moveProgress', () => {
  it('reads how far a move copied, from its step', () => {
    expect(moveProgress('Copying the data to mac: 59.0 MB of 118.0 MB')).toBe(0.5)
    expect(moveProgress('Copying the data to mac: 512 KB of 1.0 GB')).toBeCloseTo(512 / (1024 * 1024))
    expect(moveProgress('Copying the data to mac: 0 bytes of 118.0 MB')).toBe(0)
  })
  it('stays at most 1, and is null without amounts', () => {
    expect(moveProgress('Copying the data to mac: 2.0 GB of 1.0 GB')).toBe(1)
    expect(moveProgress('Backing up')).toBeNull()
    expect(moveProgress(undefined)).toBeNull()
  })
})

describe('isInProgress', () => {
  it('counts a move as on its way', () => {
    expect(isInProgress('moving')).toBe(true)
    expect(isInProgress('active')).toBe(false)
  })
})

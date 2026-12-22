import { describe, expect, it } from 'vitest'
import { isInProgress, moveProgress, serves, serviceNote, serviceWord } from './status'

describe('moveProgress', () => {
  it('reads how far a move copied, from its step', () => {
    expect(moveProgress('Copying the data to mac: 59.0 MB of 118.0 MB')).toBe(0.5)
    expect(moveProgress('Copying the data to mac: 512 KB of 1.0 GB')).toBeCloseTo(512 / (1024 * 1024))
    expect(moveProgress('Copying the data to mac: 0 bytes of 118.0 MB')).toBe(0)
    expect(moveProgress('Copying the data to mac: 512 B of 1 KB')).toBe(0.5)
    expect(moveProgress('Copying the data to mac: 59 MB of 118 MB')).toBe(0.5)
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

describe('serviceWord', () => {
  it('says what the server says, and what a newer deployment is doing', () => {
    expect(serviceWord(undefined).label).toBe('Not deployed')
    expect(serviceWord({ is: 'online' })).toMatchObject({ label: 'Online', tone: 'success', busy: false })
    expect(serviceWord({ is: 'online', doing: 'building' })).toMatchObject({ label: 'Building', tone: 'warning', busy: true })
    expect(serviceWord({ is: 'down' })).toMatchObject({ label: 'Down', tone: 'danger' })
  })
  it('keeps a failed deploy beside a service that still serves', () => {
    expect(serviceNote({ is: 'online', lastFailed: true })?.label).toBe('last deploy failed')
    expect(serviceNote({ is: 'online', lastFailed: true, lastHeld: true })).toMatchObject({ label: 'last deploy was held back', tone: 'warning' })
    expect(serviceNote({ is: 'online', doing: 'building', lastFailed: true })).toBeNull()
    expect(serves({ is: 'online', lastFailed: true })).toBe(true)
    expect(serves({ is: 'down' })).toBe(false)
  })
})

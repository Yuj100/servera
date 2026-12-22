import { expect, test } from 'vitest'
import type { ControlPlaneBackup } from '@/lib/types'
import { ownState } from './own'

const backup = (hour: number, x: Partial<ControlPlaneBackup> = {}): ControlPlaneBackup => ({ location: `control-plane/${hour}`, offsite: 'uploaded', sizeBytes: 5, sha256: 'a', createdAt: new Date(2026, 11, 22, hour).toISOString(), ...x })

test('the newest one that can be restored, and what was wrong with the last', () => {
  const good = backup(5)
  expect(ownState([])).toEqual({ good: undefined, note: undefined })
  expect(ownState([good, backup(4)])).toEqual({ good, note: undefined })
  expect(ownState([backup(6, { error: 'no node online', offsite: 'none', sizeBytes: 0 }), good])).toEqual({ good, note: 'The last one failed' })
  const here = backup(6, { error: 'no route to host', offsite: 'failed' })
  expect(ownState([here, good])).toEqual({ good: here, note: 'The last one was not copied elsewhere' })
  expect(ownState([backup(6, { error: 'the disk is full', offsite: 'none' })])).toEqual({ good: undefined, note: 'The last one failed' })
})

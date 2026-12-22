import { expect, test } from 'vitest'
import { copiesNote } from './copies'

const base = { configured: true, waiting: 0, failed: 0, logsFailed: 0, databases: 3, volumes: 1, buckets: 0, lastOffsite: new Date(2026, 11, 21, 3, 17).toISOString() }

test('what the storage elsewhere is missing, and why', () => {
  const says = (x: Partial<typeof base> & { failedReason?: string }) => copiesNote({ ...base, ...x })
  expect(says({})).toEqual({ note: undefined })
  expect(says({ waiting: 1 })).toEqual({ note: '1 backup is on the way' })
  expect(says({ waiting: 12, lastOffsite: undefined })).toEqual({ note: '12 backups are on the way' })
  expect(says({ lastOffsite: undefined })).toEqual({ note: 'Nothing was copied yet' })
  expect(says({ failed: 6, failedReason: 'connect box:23: i/o timeout' })).toEqual({ tone: 'danger', note: 'It does not answer: 6 backups did not arrive' })
  expect(says({ failed: 1, failedReason: '507 Insufficient Storage', waiting: 2 })).toEqual({ tone: 'danger', note: '1 backup did not arrive' })
  expect(says({ logsFailed: 1, failedReason: '507 Insufficient Storage' })).toEqual({ tone: 'danger', note: 'The latest changes of 1 database did not arrive' })
  expect(says({ failed: 2, logsFailed: 2, failedReason: 'connect box:23: i/o timeout' })).toEqual({ tone: 'danger', note: 'It does not answer: 2 backups and the latest changes of 2 databases did not arrive' })
})

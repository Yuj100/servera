import { describe, expect, it } from 'vitest'
import type { BucketInfo } from '@/lib/types'
import { backupWords, wouldLose } from './bucketBackup'

type Backup = NonNullable<BucketInfo['backup']>

const now = Date.parse('2026-12-22T12:00:00Z')
const ago = (min: number) => new Date(now - min * 60_000).toISOString()
const good: Backup = { offsite: true, mirroredAt: ago(24), mirrorError: '', mirroredObjects: 14310, restoreState: '', restoreDetail: '' }
const words = (backup: Partial<Backup>, objects = 14310, running = false) => backupWords({ objects, backup: { ...good, ...backup } }, running, now)

describe('the backup of a bucket', () => {
  it('says when it was made', () => {
    expect(words({})).toEqual({ value: '24 min ago' })
    expect(words({ mirroredAt: null, mirroredObjects: 0 })).toEqual({ value: 'Within the hour' })
    expect(words({ offsite: false, mirroredAt: null })).toEqual({ value: 'None' })
    // A restore that ended well is over.
    expect(words({ restoreState: 'succeeded', restoreDetail: 'Restored 3 objects' })).toEqual({ value: '24 min ago' })
  })

  it('says what it is doing', () => {
    expect(words({}, 1, true)).toEqual({ value: 'Backing up…', busy: true })
    expect(words({ restoreState: 'running' })).toEqual({ value: 'Restoring…', busy: true })
  })

  it('says how long it is behind, and why', () => {
    const mirrorError = 'copy a.pdf: s3 put servera/a.pdf: Access Denied.'
    expect(words({ mirrorError, reason: 'the other storage refuses access', mirroredAt: ago(3 * 24 * 60) })).toEqual({ problem: 'Not backed up for 3 days: the other storage refuses access', answer: mirrorError, mend: 'backup' })
    expect(words({ mirrorError, mirroredAt: ago(30 * 60) }).problem).toMatch(/^Not backed up since yesterday: /)
    expect(words({ mirrorError, mirroredAt: ago(0) }).problem).toMatch(/^Not backed up: /)
    expect(words({ mirrorError, mirroredAt: null, mirroredObjects: 0 }).problem).toBe(`Not backed up yet: ${mirrorError}`)
  })

  it('offers what the backup has when the bucket is empty or its restore stopped', () => {
    expect(words({ mirrorError: 'the bucket is empty…' }, 0)).toEqual({ problem: 'The bucket is empty, but its backup has 14,310 objects', mend: 'restore' })
    const restoreDetail = 'The restore stopped after 12 objects: read a.pdf: sftp open a.pdf: connection reset by peer'
    expect(words({ restoreState: 'failed', restoreDetail, reason: 'the other storage cannot be reached' })).toEqual({
      problem: 'The restore stopped after 12 objects: the other storage cannot be reached',
      answer: restoreDetail,
      mend: 'restore',
    })
    expect(words({ restoreState: 'failed', restoreDetail: 'The restore stopped when Servera restarted' }).problem).toBe('The restore stopped when Servera restarted')
  })

  it('knows what the backup would lose', () => {
    const broke = { ...good, restoreState: 'failed' as const }
    expect(wouldLose({ objects: 3, backup: good })).toBeUndefined()
    expect(wouldLose({ objects: 0, backup: good })).toBe('all')
    expect(wouldLose({ objects: 3, backup: broke })).toBe('some')
    expect(wouldLose({ objects: 0, backup: { ...broke, mirroredObjects: 0 } })).toBeUndefined()
    // Not known is not empty.
    expect(wouldLose({ backup: good })).toBeUndefined()
  })
})

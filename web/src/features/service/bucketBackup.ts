import { plainError, pluralize, relativeTime } from '@/lib/format'
import type { BucketInfo } from '@/lib/types'

/** What the row of a bucket's backup says: its copy in another storage, made every hour. */
export interface BackupWords {
  /** When it was made, or what it is doing. */
  value?: string
  busy?: boolean
  problem?: string
  /** What was answered, word for word, where the problem says it in fewer. */
  answer?: string
  /** What mends it: another backup, or bringing back what this one has. */
  mend?: 'backup' | 'restore'
}

type Backup = NonNullable<BucketInfo['backup']>

export function backupWords({ objects, backup }: { objects?: number; backup: Backup }, running = false, now = Date.now()): BackupWords {
  const { offsite, mirroredAt, mirrorError, mirroredObjects, restoreState, restoreDetail, reason } = backup
  if (restoreState === 'running') return { value: 'Restoring…', busy: true }
  if (running) return { value: 'Backing up…', busy: true }
  if (restoreState === 'failed') {
    // "The restore stopped after 12 objects: <what was answered>"
    const [what, ...rest] = restoreDetail.split(': ')
    return { problem: rest.length ? `${what}: ${reason ?? plainError(rest.join(': '))}` : what, answer: restoreDetail, mend: 'restore' }
  }
  if (!offsite) return { value: 'None' }
  if (mirrorError && objects === 0 && mirroredObjects > 0) return { problem: `The bucket is empty, but its backup has ${pluralize(mirroredObjects, 'object')}`, mend: 'restore' }
  if (mirrorError) return { problem: `Not backed up${behind(mirroredAt, now)}: ${reason ?? plainError(mirrorError)}`, answer: mirrorError, mend: 'backup' }
  return { value: mirroredAt ? relativeTime(mirroredAt, now) : 'Within the hour' }
}

/** What the backup would lose if the bucket were backed up as it is: all, when nothing is in it; some, when its restore broke off. */
export function wouldLose({ objects, backup }: { objects?: number; backup: Backup }): 'all' | 'some' | undefined {
  if (!backup.mirroredObjects) return undefined
  if (objects === 0) return 'all'
  return backup.restoreState === 'failed' ? 'some' : undefined
}

/** " for 3 hr", " since yesterday", " yet": how long it has not been backed up, when that is longer than a moment. */
function behind(at: string | null, now: number): string {
  if (!at) return ' yet'
  const ago = relativeTime(at, now)
  if (ago === 'just now') return ''
  return ago.endsWith(' ago') ? ` for ${ago.slice(0, -4)}` : ` since ${ago}`
}

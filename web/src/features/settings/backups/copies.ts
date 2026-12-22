// Whether the backups arrive at the storage elsewhere.
import { pluralize } from '@/lib/format'
import type { BackupOverview } from '@/lib/types'
import { sentence } from '../../backups/words'
import { storageProblem } from './problems'

/** What the row of the storage says beside its name, when there is something to say. */
export function copiesNote(o: BackupOverview): { note?: string; tone?: 'danger' } {
  const missing = [o.failed > 0 && pluralize(o.failed, 'backup'), o.logsFailed > 0 && `the latest changes of ${pluralize(o.logsFailed, 'database')}`].filter(Boolean)
  if (missing.length > 0) {
    const why = storageProblem(o.failedReason ?? '')?.summary
    return { tone: 'danger', note: sentence(`${why ? `${why}: ` : ''}${missing.join(' and ')} did not arrive`) }
  }
  if (o.waiting > 0) return { note: `${pluralize(o.waiting, 'backup')} ${o.waiting === 1 ? 'is' : 'are'} on the way` }
  return { note: o.lastOffsite ? undefined : 'Nothing was copied yet' }
}

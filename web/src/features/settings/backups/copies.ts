// Whether the backups arrive at the storage elsewhere.
import { pluralize } from '@/lib/format'
import type { BackupOverview } from '@/lib/types'
import { storageProblem } from './problems'

/** What the row of the storage says beside its name, when there is something to say. */
export function copiesNote(o: BackupOverview): { note?: string; tone?: 'danger' } {
  if (o.failed > 0) {
    const missing = `${pluralize(o.failed, 'backup')} did not arrive`
    const why = storageProblem(o.failedReason ?? '')?.summary
    return { tone: 'danger', note: why ? `${why}: ${missing}` : missing }
  }
  if (o.waiting > 0) return { note: `${pluralize(o.waiting, 'backup')} ${o.waiting === 1 ? 'is' : 'are'} on the way` }
  return { note: o.lastOffsite ? undefined : 'Nothing was copied yet' }
}

// Servera's own database: which of its backups can bring it back.
import type { ControlPlaneBackup } from '@/lib/types'

/** Whether it can be restored. One that only did not reach the storage elsewhere is still good here. */
export const isGood = (b: ControlPlaneBackup): boolean => !b.error || b.offsite === 'failed'

export interface Own {
  /** The newest one that can be restored. */
  good?: ControlPlaneBackup
  /** What was wrong with the last one. */
  note?: string
}

export function ownState(list: readonly ControlPlaneBackup[]): Own {
  const last = list[0]
  const note = !last?.error ? undefined : last.offsite === 'failed' ? 'The last one was not copied elsewhere' : 'The last one failed'
  return { good: list.find(isGood), note }
}

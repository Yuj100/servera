import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { cn } from '@/lib/cn'
import { absoluteTime, bytes } from '@/lib/format'
import type { ControlPlaneBackup } from '@/lib/types'
import { reasonOf } from '../../backups/reasons'
import { moment } from '../../backups/words'
import { isGood } from './own'
import { storageFault } from './problems'

const FIRST = 5

/** The backups of Servera's own database, and one more now. */
export function OwnBackupsDialog({
  open,
  onOpenChange,
  list,
  elsewhere,
  making,
  fresh,
  onBackUp,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  list: readonly ControlPlaneBackup[]
  /** Copies go to another storage. */
  elsewhere: boolean
  /** When the one that is being made was asked for. */
  making: number | null
  /** The one that was just made. */
  fresh: string | null
  onBackUp: () => void
}) {
  const [all, setAll] = useState(false)
  const left = all ? 0 : list.length - FIRST
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Servera’s Own Backup" description="Projects, settings and variables, daily. 14 are kept.">
        {(making || list.length > 0) && (
          <div className="pane divide-y divide-border overflow-hidden">
            {making && <Row title={moment(new Date(making).toISOString())} value={<span className="text-warning">Backing up…</span>} className="animate-fade-in" />}
            {list.slice(0, left > 0 ? FIRST : undefined).map((b) => {
              const good = isGood(b)
              return (
                <Row
                  key={b.location}
                  title={
                    <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)}>
                      {moment(b.createdAt)}
                    </time>
                  }
                  note={noteOf(b, elsewhere)}
                  tone={b.error ? 'danger' : undefined}
                  value={!good ? <span className="text-danger">Failed</span> : b.offsite === 'failed' ? <span className="text-danger">Not copied</span> : bytes(b.sizeBytes)}
                  className={cn(fresh === b.location && !b.error && 'animate-row-fresh')}
                />
              )
            })}
            {left > 0 && <ActionRow onPress={() => setAll(true)}>Show {left} More</ActionRow>}
          </div>
        )}
        <DialogFooter>
          <Button variant="primary" loading={!!making} onClick={onBackUp}>
            Back Up Now
          </Button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

/** Why it failed, or did not reach the storage elsewhere, or was never copied there. */
function noteOf(b: ControlPlaneBackup, elsewhere: boolean): string | undefined {
  if (b.offsite === 'failed') return storageFault(b.error ?? '')
  return (b.error && reasonOf(b.error)) || (elsewhere && b.offsite === 'none' ? 'On this server only' : undefined)
}

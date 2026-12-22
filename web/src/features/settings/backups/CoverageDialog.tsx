import type { LinkProps } from '@tanstack/react-router'
import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import type { BackedUp } from '@/lib/types'
import type { Covered } from './coverage'

const FIRST = 10
const MORE = 30

/** Everything that holds data and what is kept of it, what needs a look first. Each leads to its backups. */
export function CoverageDialog({ open, onOpenChange, title, rows }: { open: boolean; onOpenChange: (open: boolean) => void; title: string; rows: readonly Covered[] }) {
  const [shown, setShown] = useState(FIRST)
  const left = rows.length - shown
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={title}>
        <div className="pane divide-y divide-border overflow-hidden">
          {rows.slice(0, shown).map(({ item, value, note, tone }) => (
            <Row
              key={`${item.environmentId} ${item.volumeId ?? item.serviceId}`}
              title={
                <>
                  {item.name}
                  <span className="font-normal text-fg-muted max-sm:mt-0.5 max-sm:block max-sm:truncate max-sm:text-caption sm:ml-2.5">{placeOf(item, rows)}</span>
                </>
              }
              note={note}
              tone={tone}
              value={value}
              to={pageOf(item)}
            />
          ))}
          {left > 0 && <ActionRow onPress={() => setShown((n) => n + MORE)}>Show {Math.min(left, MORE)} More</ActionRow>}
        </div>
      </DialogContent>
    </DialogRoot>
  )
}

/** Its project; and the environment where the project has things in several of them. */
function placeOf(b: BackedUp, rows: readonly Covered[]): string {
  return rows.some((r) => r.item.projectId === b.projectId && r.item.environmentId !== b.environmentId) ? `${b.project}, ${b.environment}` : b.project
}

function pageOf(b: BackedUp): LinkProps {
  const what = b.volumeId ? { volume: b.volumeId } : { service: b.serviceId }
  return { to: '/projects/$projectId', params: { projectId: b.projectId }, search: { env: b.environmentId, ...what, tab: b.kind === 'bucket' ? undefined : 'backups' } }
}

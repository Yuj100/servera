import type { ReactNode } from 'react'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { cn } from '@/lib/cn'
import { absoluteDate, bytes, relativeTime, short } from '@/lib/format'
import type { ClusterNode } from '@/lib/types'
import { degraded, failing, meshAddress, publicAddress, whereabouts } from './node'

/** What a server is: what somebody looks up now and then, so it is not on its page. */
export function DetailsDialog({ node: n, open, onOpenChange }: { node: ClusterNode; open: boolean; onOpenChange: (o: boolean) => void }) {
  const c = n.capacity ?? {}
  const address = publicAddress(n)
  const mesh = meshAddress(n)
  const arrays = c.storage?.arrays ?? []
  const disks = c.storage?.disks ?? []
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={n.name}>
        <dl className="-my-2 divide-y divide-border">
          <Fact name="Address" copy={address}>
            {address || whereabouts(n)}
          </Fact>
          <Fact name="Private address" copy={mesh}>
            {mesh}
          </Fact>
          <Fact name="System">{[c.os, c.arch].filter(Boolean).join(' · ')}</Fact>
          <Fact name="Size">{c.cpus ? [`${c.cpus} vCPU`, c.memoryBytes && bytes(c.memoryBytes), c.diskBytes && bytes(c.diskBytes)].filter(Boolean).join(' · ') : ''}</Fact>
          <Fact name="Load">{n.online && c.load1 != null ? short(c.load1) : ''}</Fact>
          <Fact name="Servera">{[n.version, n.controlPlane && 'runs this dashboard'].filter(Boolean).join(' · ')}</Fact>
          <Fact name="Docker">{c.docker}</Fact>
          <Fact name="Joined">{absoluteDate(n.createdAt)}</Fact>
          {arrays.map((a) => (
            <Fact key={a.name} name={a.name} tone={degraded(a) ? 'danger' : undefined}>
              {[degraded(a) ? `${a.active} of ${a.devices} disks` : 'Healthy', a.level.toUpperCase().replace('RAID', 'RAID '), a.sync].filter(Boolean).join(' · ')}
            </Fact>
          ))}
          {disks.map((d) => (
            <Fact key={d.device} name={d.device} title={d.model} tone={failing(d) ? 'danger' : undefined}>
              {[failing(d) ? d.problem || 'Failing' : 'Healthy', d.wearPercent != null && `${d.wearPercent}% worn`].filter(Boolean).join(' · ')}
            </Fact>
          ))}
          {c.storage?.smartCheckedAt && disks.length > 0 && <Fact name="Disks checked">{relativeTime(c.storage.smartCheckedAt)}</Fact>}
        </dl>
      </DialogContent>
    </DialogRoot>
  )
}

/** One line: its name, and what it is, or nothing at all when it is not known. */
function Fact({ name, title, copy, tone, children }: { name: string; title?: string; copy?: string; tone?: 'danger'; children: ReactNode }) {
  if (!children) return null
  return (
    <div className="flex min-h-11 items-center gap-6 py-2 text-body">
      <dt className="shrink-0 text-fg-muted" title={title}>
        {name}
      </dt>
      <dd className={cn('flex min-w-0 flex-1 items-center justify-end gap-1 text-right tabular-nums', tone && 'text-danger')}>
        <span className="min-w-0 break-words">{children}</span>
        {copy && (
          <span className="-my-1 -mr-2">
            <CopyButton value={copy} label={`Copy ${copy}`} />
          </span>
        )}
      </dd>
    </div>
  )
}

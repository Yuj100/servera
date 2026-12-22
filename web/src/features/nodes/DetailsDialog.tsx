import { Fact, Facts } from '@/components/Fact'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { absoluteDate, bytes } from '@/lib/format'
import type { ClusterNode } from '@/lib/types'
import { diskFacts, meshAddress } from './node'

/** What a server is: what somebody looks up now and then, so it is not on its page. */
export function DetailsDialog({ node: n, open, onOpenChange }: { node: ClusterNode; open: boolean; onOpenChange: (o: boolean) => void }) {
  const c = n.capacity ?? {}
  const mesh = meshAddress(n)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={n.name}>
        <Facts className="-my-2">
          <Fact name="Private address" copy={mesh}>
            {mesh}
          </Fact>
          <Fact name="System">{[c.os, c.arch].filter(Boolean).join(' · ')}</Fact>
          <Fact name="Size">{c.cpus ? [`${c.cpus} vCPU`, c.memoryBytes && bytes(c.memoryBytes), c.diskBytes && bytes(c.diskBytes)].filter(Boolean).join(' · ') : ''}</Fact>
          <Fact name="Servera">{[n.version, n.controlPlane && 'runs this dashboard'].filter(Boolean).join(' · ')}</Fact>
          <Fact name="Docker">{c.docker}</Fact>
          <Fact name="Joined">{absoluteDate(n.createdAt)}</Fact>
          {diskFacts(c.storage).map((d) => (
            <Fact key={d.name} name={d.name} title={d.title}>
              {d.wrong ? <span className="text-danger">{d.says}</span> : d.says}
            </Fact>
          ))}
        </Facts>
      </DialogContent>
    </DialogRoot>
  )
}

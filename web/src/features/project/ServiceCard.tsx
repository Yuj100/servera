import { Handle, Position, type Node, type NodeProps } from '@xyflow/react'
import { HardDrive } from 'lucide-react'
import { memo, useContext, useEffect, useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { StatusDot } from '@/components/ui/Badge'
import { cn } from '@/lib/cn'
import { openHost, primaryDomain } from '@/lib/domainState'
import { bytes, pluralize } from '@/lib/format'
import { pendingChanges } from '@/lib/pending'
import { serves, serviceNote, serviceWord, toneText } from '@/lib/status'
import type { CanvasService } from '@/lib/types'
import { NODE_WIDTH } from './canvasLayout'
import { OpenVolume } from './openVolume'
import { ServicePulse } from './ServicePulse'

export type ServiceNodeType = Node<{ item: CanvasService }, 'service'>

/** Time since a moment, as a clock that ticks while `on`: "1:42". */
function useElapsed(since: string | null | undefined, on: boolean): string {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!on) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [on])
  if (!since || !on) return ''
  const s = Math.max(0, Math.floor((now - new Date(since).getTime()) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

/** The one line under a service's name: trouble before work, work before changes, else where it answers. */
function useLine(item: CanvasService): { text: string; className: string } | null {
  const word = serviceWord(item.state)
  const note = serviceNote(item.state)
  const current = item.next ?? item.deployment
  const elapsed = useElapsed(current?.buildStartedAt ?? current?.createdAt, word.busy)
  const pending = pendingChanges(item)
  const need = item.attention?.[0]
  const domain = primaryDomain(item.domains) ?? item.domains[0]
  if (word.busy) return { text: [word.label, elapsed].filter(Boolean).join(' · '), className: 'text-warning tabular-nums' }
  if (word.tone === 'danger') return { text: word.label, className: 'text-danger' }
  if (note) return { text: note.label, className: toneText[note.tone] }
  if (need) return { text: need.title, className: 'text-warning' }
  if (pending.any) return { text: pluralize(pending.count, 'change'), className: 'text-change' }
  if (!serves(item.state)) return { text: word.label, className: 'text-fg-muted' }
  if (domain) return { text: openHost(domain), className: 'text-fg-muted' }
  return null
}

/**
 * A service on the map (experience.md, "The map"): what it is, one line that matters now, and a dot.
 * The rest is inside, one press closer. The disk it keeps hangs under its card.
 */
export const ServiceCard = memo(function ServiceCard({ data: { item } }: NodeProps<ServiceNodeType>) {
  const openVolume = useContext(OpenVolume)
  const { service, config, volumes } = item
  const word = serviceWord(item.state)
  const line = useLine(item)
  const pending = pendingChanges(item).any && !word.busy
  const volume = volumes[0]
  return (
    <div
      role="button"
      aria-label={[service.name, word.label, line && line.text !== word.label && line.text].filter(Boolean).join(', ')}
      className="group/card cursor-pointer rounded-card transition-transform duration-surface active:scale-[0.985]"
      style={{ width: NODE_WIDTH }}
    >
      {/* Connections are drawn between the cards' sides (ConnectionEdge); React Flow only needs a
          handle of each kind to accept them. */}
      <Handle type="target" position={Position.Top} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <Handle type="source" position={Position.Bottom} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <div
        data-approach={`service:${service.id}`}
        className={cn(
          'relative z-[1] flex h-20 items-center gap-3.5 rounded-card bg-surface pr-5 pl-[18px] shadow-card transition-shadow duration-surface group-hover/card:shadow-card-hover',
          word.busy && 'node-busy',
        )}
      >
        <ServiceIcon service={service} source={config.source} className="size-8 bg-transparent [&_img]:size-[28px] [&_svg]:size-[24px]" />
        <div className="min-w-0 flex-1">
          <p className="truncate text-subtitle leading-tight font-semibold tracking-[-0.01em]">{service.name}</p>
          {line && <p className={cn('mt-1 truncate text-caption leading-tight', line.className)}>{line.text}</p>}
        </div>
        {pending ? <span aria-hidden className="size-2 shrink-0 rounded-full bg-change" /> : <StatusDot info={word} />}
        {serves(item.state) && <ServicePulse id={service.id} />}
      </div>
      {volume && (
        <button
          type="button"
          data-approach={`volume:${volume.id}`}
          onClick={(e) => {
            e.stopPropagation()
            openVolume(volume.id)
          }}
          aria-label={`Volume ${volume.name}`}
          title={volume.mountPath}
          className="nodrag -mt-5 flex w-full items-center gap-2 rounded-b-card bg-surface-2 px-5 pt-7 pb-2 text-caption text-fg-muted transition-colors hover:text-fg"
        >
          <HardDrive className="size-3.5 shrink-0" />
          <span className="tabular-nums">{volume.usedBytes > 0 ? bytes(volume.usedBytes) : volume.name}</span>
        </button>
      )}
    </div>
  )
})

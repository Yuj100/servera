import { Background, BackgroundVariant, Handle, Position, ReactFlow, ReactFlowProvider, useReactFlow, type EdgeTypes, type Node, type NodeProps, type NodeTypes } from '@xyflow/react'
import { EthernetPort, Globe, HardDrive } from 'lucide-react'
import { memo, useEffect, useMemo, useRef, useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { NODE_WIDTH } from '@/features/project/canvasLayout'
import { ConnectionEdge, type ConnectionEdgeType } from '@/features/project/ConnectionEdge'
import { cn } from '@/lib/cn'
import type { ComposePreview, ComposeService } from '@/lib/types'
import { cardLine, nameOf, plannedKind } from './composeText'

type PlannedNodeType = Node<{ service: ComposeService }, 'planned'>

/** Clear of the pill at its foot. */
const FIT = { maxZoom: 1, padding: { top: '32px', bottom: '96px', x: '7%' } } as const

const REACHED = {
  domain: { icon: Globe, label: 'Gets a domain' },
  tcp: { icon: EthernetPort, label: 'Gets a TCP proxy' },
} as const

/** A service that is not there yet, as its card will look on the project's map (ServiceCard). */
const PlannedCard = memo(function PlannedCard({ data: { service: s } }: NodeProps<PlannedNodeType>) {
  const line = cardLine(s)
  const reached = !s.build && s.public ? REACHED[s.public] : undefined
  const volumes = s.volumes ?? []
  return (
    <div
      role="button"
      aria-label={[nameOf(s), line.text, reached?.label].filter(Boolean).join(', ')}
      className="group/card cursor-pointer rounded-card transition-transform duration-surface active:scale-[0.985]"
      style={{ width: NODE_WIDTH }}
    >
      <Handle type="target" position={Position.Top} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <Handle type="source" position={Position.Bottom} isConnectable={false} className="!pointer-events-none !opacity-0" />
      <div className="relative z-[1] flex h-20 items-center gap-3.5 rounded-card bg-surface pr-5 pl-[18px] shadow-card transition-shadow duration-surface group-hover/card:shadow-card-hover">
        <ServiceIcon {...plannedKind(s)} className="size-8 bg-transparent [&_img]:size-[28px] [&_svg]:size-[24px]" />
        <div className="min-w-0 flex-1">
          <p className="truncate text-subtitle leading-tight font-semibold tracking-[-0.01em]">{nameOf(s)}</p>
          <p title={line.text} className={cn('mt-1 truncate text-caption leading-tight', line.warn ? 'text-warning' : 'text-fg-muted')}>
            {line.text}
          </p>
        </div>
        {reached && (
          <span title={reached.label}>
            <reached.icon className="size-4 text-fg-subtle" aria-hidden />
          </span>
        )}
      </div>
      {volumes.length > 0 && (
        <div className="-mt-5 flex w-full items-center gap-2 rounded-b-card bg-surface-2 px-5 pt-7 pb-2 text-caption text-fg-muted" title={volumes.map((v) => v.path).join('\n')}>
          <HardDrive className="size-3.5 shrink-0" aria-hidden />
          <span className="min-w-0 truncate">{volumes[0].path}</span>
          {volumes.length > 1 && <span className="shrink-0">+{volumes.length - 1}</span>}
        </div>
      )}
    </div>
  )
})

const nodeTypes: NodeTypes = { planned: PlannedCard as NodeTypes[string] }
const edgeTypes: EdgeTypes = { connection: ConnectionEdge as EdgeTypes[string] }

/** The project the file becomes: the same cards, lines and places as on its map. */
export function PlanMap({ preview, onOpen }: { preview?: ComposePreview; onOpen: (service: string) => void }) {
  const [hovered, setHovered] = useState<string>()
  const services = useMemo(() => preview?.plan.services ?? [], [preview])
  const nodes = useMemo<PlannedNodeType[]>(
    () =>
      services.map((s) => {
        const [x, y] = preview?.positions[s.name] ?? [0, 0]
        return { id: s.name, type: 'planned', position: { x, y }, data: { service: s }, width: NODE_WIDTH }
      }),
    [services, preview],
  )
  const edges = useMemo<ConnectionEdgeType[]>(() => {
    const names = new Set(services.map((s) => s.name))
    return services.flatMap((s) =>
      (s.uses ?? [])
        .filter((u) => names.has(u))
        .map((u) => {
          const touched = hovered === s.name || hovered === u
          return {
            id: `${s.name}->${u}`,
            type: 'connection' as const,
            source: s.name,
            target: u,
            selectable: false,
            focusable: false,
            zIndex: touched ? 1 : 0,
            ariaLabel: `${s.name} uses ${u}`,
            data: { keys: [], active: touched },
          }
        }),
    )
  }, [services, hovered])
  return (
    <ReactFlowProvider>
      <div
        className="h-full w-full"
        onKeyDown={(e) => {
          const card = e.target as HTMLElement
          if ((e.key !== 'Enter' && e.key !== ' ') || !card.matches('.react-flow__node')) return
          e.preventDefault()
          onOpen(card.dataset.id!)
        }}
      >
        <ReactFlow<PlannedNodeType, ConnectionEdgeType>
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          onNodeMouseEnter={(_e, n) => setHovered(n.id)}
          onNodeMouseLeave={() => setHovered(undefined)}
          onNodeClick={(_e, n) => onOpen(n.id)}
          nodesConnectable={false}
          nodesDraggable={false}
          elementsSelectable={false}
          nodesFocusable
          fitView
          fitViewOptions={FIT}
          minZoom={0.1}
          maxZoom={1.75}
          deleteKeyCode={null}
        >
          <Background variant={BackgroundVariant.Dots} gap={20} size={1.4} color="var(--canvas-dot)" />
          <Fit names={services.map((s) => s.name).join('\n')} />
        </ReactFlow>
      </div>
    </ReactFlowProvider>
  )
}

/** Shows everything again when other services stand on the map, or the map got another size; never for a keystroke. */
function Fit({ names }: { names: string }) {
  const flow = useReactFlow()
  const shown = useRef('')
  useEffect(() => {
    if (!names) return void (shown.current = '')
    const first = !shown.current
    shown.current = names
    // The new cards are measured first.
    const frame = requestAnimationFrame(() => void flow.fitView({ ...FIT, duration: first ? 0 : 280 }))
    return () => cancelAnimationFrame(frame)
  }, [names, flow])
  useEffect(() => {
    const el = document.querySelector('.react-flow')
    if (!el) return
    let last = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    const watch = new ResizeObserver(([e]) => {
      const width = Math.round(e.contentRect.width)
      if (width === last) return
      const first = !last
      last = width
      if (first) return
      clearTimeout(timer)
      timer = setTimeout(() => void flow.fitView({ ...FIT, duration: 280 }), 150)
    })
    watch.observe(el)
    return () => {
      watch.disconnect()
      clearTimeout(timer)
    }
  }, [flow])
  return null
}

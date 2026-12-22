import {
  Background,
  BackgroundVariant,
  ReactFlow,
  useNodesState,
  useReactFlow,
  type EdgeTypes,
  type NodeTypes,
  type ReactFlowInstance,
} from '@xyflow/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { LayoutDashboard, Maximize, Minus, Plus } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { keys, useUpdateService } from '@/lib/queries'
import type { CanvasService, Connection } from '@/lib/types'
import { ConnectionEdge, type ConnectionEdgeType } from './ConnectionEdge'
import { layoutPositions, NODE_WIDTH } from './canvasLayout'
import { OpenVolume } from './openVolume'
import { PulseContext, usePulses } from './pulse'
import { ServiceCard, type ServiceNodeType } from './ServiceCard'

/** The canvas's dot spacing; cards snap to it. */
const GRID = 20

/** The map clears the bar above it and the places or the changes below it. */
const FIT = { maxZoom: 1, padding: { top: '88px', bottom: '96px', x: '6%' } } as const

/**
 * The project as a map (experience.md, "The map"): its services where they were put, and who uses
 * whom. Pressing one comes closer to it.
 */
export function ProjectCanvas({
  projectId,
  environmentId,
  services,
  connections,
  onOpen,
  onOpenVolume,
  onCreate,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
  connections: Connection[]
  onOpen: (id: string) => void
  onOpenVolume: (id: string) => void
  onCreate: () => void
}) {
  const [nodes, setNodes, onNodesChange] = useNodesState<ServiceNodeType>([])
  const flow = useRef<ReactFlowInstance<ServiceNodeType, ConnectionEdgeType> | null>(null)
  const update = useUpdateService(projectId)
  const positions = useMemo(() => layoutPositions(services), [services])
  const pulse = usePulses(projectId, environmentId, services.length > 0)
  const [hovered, setHovered] = useState<string | undefined>()
  // Where the menu of the empty map was asked for.
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const arrange = useArrange(projectId, environmentId, () => void flow.current?.fitView({ ...FIT, duration: 440 }))

  const edges = useMemo<ConnectionEdgeType[]>(() => {
    const byId = new Map(services.map((s) => [s.service.id, s.service.name]))
    return connections
      .filter((c) => byId.has(c.from) && byId.has(c.to))
      .map((c) => {
        const touched = hovered !== undefined && (c.from === hovered || c.to === hovered)
        return {
          id: `${c.from}->${c.to}`,
          type: 'connection' as const,
          source: c.from,
          target: c.to,
          selectable: false,
          focusable: false,
          zIndex: touched ? 1 : 0,
          ariaLabel: `${byId.get(c.from)} uses ${byId.get(c.to)} (${c.keys.join(', ')})`,
          data: { keys: c.keys, active: touched },
        }
      })
  }, [connections, hovered, services])

  // Merge fresh server data into the controlled nodes without disturbing a drag in progress.
  useEffect(() => {
    setNodes((prev) => {
      const byId = new Map(prev.map((n) => [n.id, n]))
      return services.map((item) => {
        const id = item.service.id
        const existing = byId.get(id)
        const keepLocal = existing && (existing.dragging || update.isPending)
        return {
          id,
          type: 'service' as const,
          position: keepLocal ? existing.position : (positions.get(id) ?? { x: 0, y: 0 }),
          data: { item },
          width: NODE_WIDTH,
          dragging: existing?.dragging,
        }
      })
    })
    // update.isPending intentionally omitted: it only guards against snapping back mid-save.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [services, positions, setNodes])

  return (
    <OpenVolume.Provider value={onOpenVolume}>
      <PulseContext.Provider value={pulse}>
        <div
          className="group/map h-full w-full"
          aria-label="Services"
          onKeyDown={(e) => {
            const card = e.target as HTMLElement
            if ((e.key !== 'Enter' && e.key !== ' ') || !card.matches('.react-flow__node')) return
            e.preventDefault()
            onOpen(card.dataset.id!)
          }}
        >
          <ReactFlow<ServiceNodeType, ConnectionEdgeType>
            nodes={nodes}
            edges={edges}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onInit={(i) => void (flow.current = i)}
            onNodeMouseEnter={(_e, n) => setHovered(n.id)}
            onNodeMouseLeave={() => setHovered(undefined)}
            onNodesChange={onNodesChange}
            onNodeClick={(_e, n) => onOpen(n.id)}
            onPaneContextMenu={(e) => {
              e.preventDefault()
              setMenu({ x: e.clientX, y: e.clientY })
            }}
            onNodeDragStop={(_e, _n, dragged) => {
              // Persist the dragged cards, and pin any auto-placed cards where they are shown so
              // the client-side layout does not reshuffle them once the stack is broken up.
              const moved = new Map(dragged.map((n) => [n.id, n]))
              for (const n of nodes.map((n) => moved.get(n.id) ?? n)) {
                const x = Math.round(n.position.x)
                const y = Math.round(n.position.y)
                const svc = n.data.item.service
                if (svc.canvasX === x && svc.canvasY === y) continue
                update.mutate({ id: n.id, canvasX: x, canvasY: y })
              }
            }}
            nodesConnectable={false}
            // Cards move dot by dot, so they line up by themselves.
            snapToGrid
            snapGrid={[GRID, GRID]}
            elementsSelectable={false}
            nodesFocusable
            selectNodesOnDrag={false}
            fitView
            fitViewOptions={FIT}
            minZoom={0.25}
            maxZoom={1.75}
            deleteKeyCode={null}
          >
            <Background variant={BackgroundVariant.Dots} gap={GRID} size={1.4} color="var(--canvas-dot)" />
            <RefitOnResize />
            {services.length > 0 && <Zoom />}
          </ReactFlow>
          {services.length === 0 && (
            <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
              <Button variant="primary" size="lg" className="pointer-events-auto animate-rise" icon={<Plus className="size-[18px]" />} onClick={onCreate}>
                Add Your First Service
              </Button>
            </div>
          )}
          <MenuRoot open={!!menu} onOpenChange={(o) => !o && setMenu(null)}>
            <MenuTrigger asChild>
              <span aria-hidden className="fixed size-0" style={{ left: menu?.x, top: menu?.y }} />
            </MenuTrigger>
            <MenuContent align="start">
              <MenuItem icon={<Plus />} onSelect={onCreate}>
                Add…
              </MenuItem>
              <MenuItem icon={<LayoutDashboard />} disabled={services.length < 2 || arrange.isPending} onSelect={() => arrange.mutate()}>
                Arrange
              </MenuItem>
              <MenuItem icon={<Maximize />} disabled={services.length === 0} onSelect={() => void flow.current?.fitView({ ...FIT, duration: 280 })}>
                Show Everything
              </MenuItem>
            </MenuContent>
          </MenuRoot>
        </div>
      </PulseContext.Provider>
    </OpenVolume.Provider>
  )
}

/**
 * Lays the map out again from the connections: apps above what they use, databases at the bottom.
 * The cards glide to their places, and Undo puts them back.
 */
function useArrange(projectId: string, environmentId: string, fit: () => void) {
  const qc = useQueryClient()
  const settle = async () => {
    const el = document.querySelector('.react-flow')
    el?.classList.add('canvas-gliding')
    setTimeout(() => el?.classList.remove('canvas-gliding'), 600)
    await qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
    requestAnimationFrame(fit)
  }
  return useMutation({
    mutationFn: () => api.arrangeCanvas(projectId, environmentId),
    onSuccess: async ({ before }) => {
      await settle()
      toast.success('Arranged', {
        action: {
          label: 'Undo',
          onClick: () =>
            void Promise.all(Object.entries(before).map(([id, p]) => api.updateService(id, { canvasX: p.x, canvasY: p.y }))).then(settle),
        },
      })
    },
  })
}

/** Zooming by hand, for a mouse without a wheel; shown while the pointer is over the map. */
function Zoom() {
  const flow = useReactFlow()
  const items = [
    { label: 'Zoom Out', icon: <Minus />, run: () => flow.zoomOut({ duration: 220 }) },
    { label: 'Show Everything', icon: <Maximize />, run: () => flow.fitView({ ...FIT, duration: 280 }) },
    { label: 'Zoom In', icon: <Plus />, run: () => flow.zoomIn({ duration: 220 }) },
  ]
  return (
    <div className="absolute bottom-4 left-4 z-10 flex rounded-full bg-material p-1 opacity-0 shadow-float backdrop-blur-xl transition-opacity duration-surface group-hover/map:opacity-100 focus-within:opacity-100 pointer-coarse:hidden">
      {items.map((i) => (
        <button
          key={i.label}
          type="button"
          title={i.label}
          aria-label={i.label}
          onClick={() => void i.run()}
          className="flex size-8 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg [&>svg]:size-4"
        >
          {i.icon}
        </button>
      ))}
    </div>
  )
}

/**
 * When the screen changes shape (a folding phone opened or closed, a tablet turned), the project
 * is fitted to it again, so it never sits half off the new screen (ADR 0049). Small changes, as an
 * address bar sliding away, leave the view where it is.
 */
function RefitOnResize() {
  const flow = useReactFlow<ServiceNodeType>()
  useEffect(() => {
    const el = document.querySelector('.react-flow')
    if (!el) return
    let fitted: { width: number; height: number } | null = null
    // The size settles over a few frames after a fold: the refit waits for the last of them.
    let timer: ReturnType<typeof setTimeout> | undefined
    const watch = new ResizeObserver(([e]) => {
      const { width, height } = e.contentRect
      if (!width || !height) return
      const last = fitted
      if (!last) return void (fitted = { width, height })
      const turned = width > height !== last.width > last.height
      const changed = Math.abs(width - last.width) / last.width > 0.2 || Math.abs(height - last.height) / last.height > 0.2
      if (!turned && !changed) return
      fitted = { width, height }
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

const nodeTypes: NodeTypes = { service: ServiceCard as NodeTypes[string] }
const edgeTypes: EdgeTypes = { connection: ConnectionEdge as EdgeTypes[string] }

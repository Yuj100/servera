import { Background, BackgroundVariant, ReactFlow, useNodesState, type EdgeTypes, type NodeTypes, type ReactFlowInstance } from '@xyflow/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { flushSync } from 'react-dom'
import { toast } from 'sonner'
import { EmptyProject } from '@/features/add/EmptyProject'
import { api, errorMessage } from '@/lib/api'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { keys, useUpdateService } from '@/lib/queries'
import type { CanvasService, Connection } from '@/lib/types'
import { useCanDeploy } from '@/lib/workspace'
import { ConnectionEdge, type ConnectionEdgeType } from './ConnectionEdge'
import { CARD_WITH_VOLUME, GRID, layoutPositions, NODE_WIDTH, restingPlace, type Point } from './canvasLayout'
import { MapContext } from './mapContext'
import { cardTowards, isArrow, readingOrder } from './mapKeys'
import { Distance, RefitOnResize, Zoom } from './MapControls'
import { CardMenu, GroundMenu, type Asked } from './MapMenus'
import { offerMap } from './mapOnScreen'
import { AWAY, distanceOf, fitting, glide } from './mapView'
import { PulseContext, usePulses } from './pulse'
import { ServiceCard, type ServiceNodeType } from './ServiceCard'
import { useHold } from './useHold'

/**
 * The project as a map (experience.md, "The map"): its services where they were put, and who uses
 * whom. Pressing one comes closer to it.
 */
export function ProjectCanvas({
  projectId,
  environmentId,
  services,
  connections,
  openId,
  onOpen,
  onOpenVolume,
  onCreate,
}: {
  projectId: string
  environmentId: string
  services: CanvasService[]
  connections: Connection[]
  /** The service whose page lies over the map. */
  openId?: string
  onOpen: (id: string) => void
  onOpenVolume: (id: string) => void
  onCreate: () => void
}) {
  const mayChange = useCanDeploy(projectId)
  const [nodes, setNodes, onNodesChange] = useNodesState<ServiceNodeType>([])
  const flow = useRef<ReactFlowInstance<ServiceNodeType, ConnectionEdgeType> | null>(null)
  const map = useRef<HTMLDivElement>(null)
  const { places, put } = usePlaces(projectId, services)
  // The hand that moves things now: a finger moves the map and holds a card to take it along (useHold.ts).
  const [finger, setFinger] = useState(() => window.matchMedia('(pointer: coarse)').matches)
  const pulse = usePulses(projectId, environmentId, services.length > 0)
  // The card that is pointed at, or has the focus: its connections light up.
  const [touched, setTouched] = useState<string | undefined>()
  const [asked, setAsked] = useState<Asked | null>(null)
  const [menuOpen, setMenuOpen] = useState(false)
  // The same object at every drawing: React Flow takes a new one for what a move under way should do.
  const [atFirst] = useState(fitting)
  const showAll = useCallback((ms = 280) => void flow.current?.fitView({ ...fitting(), duration: glide(ms) }), [])
  const arrange = useArrange(projectId, environmentId, map, () => showAll(440))
  const mayArrange = mayChange && services.length > 1
  const { mutate: arrangeNow } = arrange
  useEffect(() => {
    if (openId || services.length === 0) return
    return offerMap({ showAll, arrange: mayArrange ? () => arrangeNow() : undefined })
  }, [openId, services.length, mayArrange, arrangeNow, showAll])

  const edges = useMemo<ConnectionEdgeType[]>(() => {
    const names = new Map(services.map((s) => [s.service.id, s.service.name]))
    const used = [...new Set(connections.map((c) => c.to))]
    return connections
      .filter((c) => names.has(c.from) && names.has(c.to))
      .map((c) => {
        const active = touched !== undefined && (c.from === touched || c.to === touched)
        return {
          id: `${c.from}->${c.to}`,
          type: 'connection' as const,
          source: c.from,
          target: c.to,
          selectable: false,
          focusable: false,
          zIndex: active ? 1 : 0,
          ariaLabel: `${names.get(c.from)} uses ${names.get(c.to)} (${c.keys.join(', ')})`,
          data: { keys: c.keys, active, track: used.indexOf(c.to) },
        }
      })
  }, [connections, touched, services])

  // Cards are drawn once they are measured, and the map is fitted in the same moment. What that changes on
  // them was never seen, so it does not fold away before the eyes (data-arriving in index.css).
  const [arrived, setArrived] = useState(false)
  const drawn = nodes.some((n) => n.measured)
  useEffect(() => {
    if (!drawn) return
    const seen = setTimeout(() => setArrived(true), 100)
    return () => clearTimeout(seen)
  }, [drawn])
  // For the styles (index.css, "The map"). React has no part in it, so zooming draws no card again, and
  // near by, where everything has its own size, it changes nothing at all.
  const tellDistance = useCallback((zoom: number) => {
    if (!map.current) return
    map.current.style.setProperty('--zoom', `${Math.min(1, Math.round(zoom * 1000) / 1000)}`)
    map.current.dataset.distance = distanceOf(zoom)
  }, [])

  // What the server says, laid over the cards without disturbing one that is being moved. A card
  // whose face stays the same stays the same object, so it is not drawn again.
  const known = useRef<Set<string> | null>(null)
  useEffect(() => {
    const before = known.current
    known.current = new Set(services.map((s) => s.service.id))
    setNodes((prev) => {
      const were = new Map(prev.map((n) => [n.id, n]))
      const node = (item: CanvasService): ServiceNodeType => {
        const id = item.service.id
        const was = were.get(id)
        const at = places.get(id)!
        const position = was && (was.dragging || (was.position.x === at.x && was.position.y === at.y)) ? was.position : at
        const data = was && sameFace(was.data.item, item) ? was.data : { item }
        const className = was ? was.className : before && !before.has(id) ? 'is-new' : undefined
        if (was && was.position === position && was.data === data) return was
        return { ...was, id, type: 'service', position, data, className, width: NODE_WIDTH, domAttributes: PLAIN }
      }
      const now = new Map(services.map((item) => [item.service.id, node(item)]))
      if (prev.length === 0) return inOrder([...now.values()])
      const next = [...new Set([...were.keys(), ...now.keys()])].flatMap((id) => now.get(id) ?? [])
      return next.length === prev.length && next.every((n, i) => n === prev[i]) ? prev : next
    })
    // One that was added somewhere else is brought into view. The first one was nowhere before: it is just there.
    const first = before?.size === 0
    const added = before ? services.filter((s) => !before.has(s.service.id)).map((s) => places.get(s.service.id)!) : []
    if (added.length > 0 && (first || added.some((p) => !inView(p, flow.current, map.current)))) {
      requestAnimationFrame(() => void flow.current?.fitView({ ...fitting(), duration: first || map.current?.closest('[inert]') ? 0 : glide(440) }))
    }
  }, [services, places, setNodes])

  // Behind an open page the map moves to its card, so going back always ends at one that is seen whole.
  const show = useEffectEvent((id: string) => {
    const at = places.get(id)
    if (at) bringIntoView(at, flow.current, map.current, 0)
  })
  useEffect(() => {
    if (!openId) return
    const covered = setTimeout(() => show(openId), 500)
    return () => clearTimeout(covered)
  }, [openId])

  // A press that only closes a menu opens nothing.
  const dismissing = useRef(false)
  const last = useRef<string | undefined>(undefined)
  const open = useCallback(
    (id: string) => {
      if (dismissing.current) return
      // From afar a card is smaller than a finger: the first tap comes nearer to it.
      if (finger && (flow.current?.getZoom() ?? 1) < AWAY) {
        return void flow.current?.fitView({ nodes: [{ id }], maxZoom: 0.8, duration: glide(440) })
      }
      last.current = id
      onOpen(id)
    },
    [onOpen, finger],
  )
  const many = services.length > 12
  const doings = useMemo(
    () => ({
      open,
      openVolume: (id: string) => !dismissing.current && onOpenVolume(id),
      href: (id: string) => `/projects/${projectId}?env=${environmentId}&service=${id}`,
      many,
    }),
    [open, onOpenVolume, projectId, environmentId, many],
  )

  const goTo = (id: string) => map.current?.querySelector<HTMLElement>(`[data-card="${id}"]`)?.focus({ preventScroll: true })
  const walking = useRef(false)
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    walking.current = e.key === 'Tab' || isArrow(e.key)
    // Tab goes through the cards as they stand. Only now are they put in that order in the page as well: one
    // that changes its place there cannot glide to its place on the map.
    if (e.key === 'Tab') flushSync(() => setNodes(inOrder))
    if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || isTypingTarget(e.target) || overlayOpen() || map.current?.closest('[inert]')) return
    const on = cardAt(document.activeElement)
    // The focus is nowhere, or on the map: elsewhere the keys belong to what has it.
    if (document.activeElement !== document.body && !on) return
    if (e.key === ' ' && on && document.activeElement?.matches('[data-card]')) {
      e.preventDefault()
      return open(on)
    }
    if (!isArrow(e.key)) return
    const cards = nodes.map((n) => ({ id: n.id, ...n.position }))
    const to = on ? cardTowards(cards, on, e.key) : (cards.find((c) => c.id === last.current) ?? readingOrder(cards)[0])?.id
    e.preventDefault()
    if (to) goTo(to)
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // For who may only look a card is a link, with the browser's own menu.
  const hasMenu = (id?: string) => !id || mayChange
  const ask = (at: Point, id?: string) => {
    if (!hasMenu(id)) return
    setAsked((was) => ({ id, ...at, finger, n: (was?.n ?? 0) + 1 }))
    setMenuOpen(true)
  }
  const under = (id: string): Point => {
    const card = map.current?.querySelector(`[data-card="${id}"]`)?.getBoundingClientRect()
    return { x: card?.left ?? 0, y: card?.bottom ?? 0 }
  }
  const askWith = (e: MouseEvent | ReactMouseEvent, id?: string) => {
    if (!hasMenu(id)) return
    e.preventDefault()
    if (finger) return // some browsers say this too while a finger is held
    // The menu key has no place of its own: the card has.
    ask(id && !e.clientX && !e.clientY ? under(id) : { x: e.clientX, y: e.clientY }, id)
  }

  /** Over the others, and still while it comes to rest. */
  const lift = (id: string, className?: string) =>
    setNodes((prev) =>
      prev.map((n) => {
        const zIndex = n.id === id ? 1 : 0
        return (n.zIndex ?? 0) === zIndex && !className ? n : { ...n, zIndex, ...(zIndex && className ? { className, dragging: true } : undefined) }
      }),
    )
  const letGo = (id: string, at: Point) => {
    const to = restingPlace(
      at,
      nodes.filter((n) => n.id !== id).map((n) => n.position),
    )
    if (to.x !== at.x || to.y !== at.y) settle(map.current)
    setNodes((prev) => prev.map((n) => (n.id === id ? { ...n, position: to, className: undefined, dragging: false } : n)))
    put(id, to)
  }
  // The card a finger took along: where it stood, and where it is now.
  const held = useRef({ from: { x: 0, y: 0 }, at: { x: 0, y: 0 } })
  useHold(map, {
    ask: (at, id) => {
      dismissing.current = true // letting go is no press
      ask(id ? under(id) : at, id)
    },
    lift: (id) => {
      const card = nodes.find((n) => n.id === id)
      if (!mayChange || !card) return false
      setMenuOpen(false)
      held.current = { from: card.position, at: card.position }
      lift(id, 'is-held')
      return true
    },
    move: (id, by) => {
      const { from, at: was } = held.current
      const zoom = flow.current?.getZoom() ?? 1
      const on = (v: number) => Math.round(v / GRID) * GRID
      const at = { x: on(from.x + by.x / zoom), y: on(from.y + by.y / zoom) }
      if (at.x === was.x && at.y === was.y) return
      held.current.at = at
      setNodes((prev) => prev.map((n) => (n.id === id ? { ...n, position: at } : n)))
    },
    drop: (id) => letGo(id, held.current.at),
  })
  const menu = asked && { asked, open: menuOpen, onClose: () => setMenuOpen(false) }
  const askedNode = asked?.id ? services.find((s) => s.service.id === asked.id) : undefined

  return (
    <>
      <MapContext.Provider value={doings}>
        <PulseContext.Provider value={pulse}>
          <div
            ref={map}
            className="map group/map h-full w-full"
            data-distance="near"
            data-arriving={!arrived || undefined}
            role="group"
            aria-label="Services"
            onPointerDownCapture={(e) => {
              dismissing.current = menuOpen
              setFinger(e.pointerType === 'touch')
            }}
            onFocus={(e) => {
              if (!e.target.matches(':focus-visible')) return
              const id = cardAt(e.target)
              setTouched(id)
              const node = nodes.find((n) => n.id === id)
              if (node && walking.current) bringIntoView(node.position, flow.current, map.current, glide(280))
            }}
            onBlur={() => setTouched(undefined)}
          >
            <ReactFlow<ServiceNodeType, ConnectionEdgeType>
              nodes={nodes}
              edges={edges}
              nodeTypes={nodeTypes}
              edgeTypes={edgeTypes}
              onInit={(i) => void (flow.current = i)}
              onNodesChange={onNodesChange}
              onNodeMouseEnter={(_e, n) => setTouched(n.id)}
              onNodeMouseLeave={() => setTouched(undefined)}
              onNodeContextMenu={(e, n) => askWith(e, n.id)}
              onPaneContextMenu={(e) => askWith(e)}
              onNodeDragStart={(_e, node) => lift(node.id)}
              onNodeDragStop={(_e, node) => letGo(node.id, node.position)}
              // Cards move dot by dot, so they line up by themselves.
              snapToGrid
              snapGrid={DOTS}
              nodesDraggable={mayChange && !finger}
              nodesConnectable={false}
              elementsSelectable={false}
              // The cards are links, and the arrows go from one to the next (mapKeys.ts).
              nodesFocusable={false}
              edgesFocusable={false}
              disableKeyboardA11y
              panActivationKeyCode={null}
              deleteKeyCode={null}
              fitView
              fitViewOptions={atFirst}
              minZoom={0.1}
              maxZoom={1.75}
            >
              <Background variant={BackgroundVariant.Dots} gap={GRID} size={1.5} color="var(--canvas-dot)" />
              <Distance onChange={tellDistance} />
              <RefitOnResize map={map} />
              {/* It lies on the window, not on the map: it does not come closer with it. */}
              {services.length > 0 && !openId && <Zoom />}
            </ReactFlow>
            {services.length === 0 && <EmptyProject projectId={projectId} environmentId={environmentId} />}
          </div>
        </PulseContext.Provider>
      </MapContext.Provider>
      {menu &&
        (asked.id
          ? askedNode && <CardMenu key={asked.id} {...menu} projectId={projectId} environmentId={environmentId} node={askedNode} />
          : (mayChange || services.length > 0) && (
              <GroundMenu
                {...menu}
                onAdd={mayChange ? onCreate : undefined}
                onArrange={mayArrange && !arrange.isPending ? () => arrange.mutate() : undefined}
                onShowAll={services.length > 0 ? () => showAll() : undefined}
              />
            ))}
    </>
  )
}

function inOrder(nodes: ServiceNodeType[]): ServiceNodeType[] {
  const ordered = readingOrder(nodes.map((n) => ({ id: n.id, ...n.position, n }))).map((c) => c.n)
  return ordered.every((n, i) => n === nodes[i]) ? nodes : ordered
}

/** The card an element belongs to, by its service. */
const cardAt = (el: Element | null) => el?.closest<HTMLElement>('.react-flow__node')?.dataset.id

/** React Flow calls every node a "node"; ours is only what holds a link. */
const PLAIN = { 'aria-roledescription': undefined }

/** Readings change every time the canvas is read, and no card shows them. */
const READINGS = new Set<string>(['cpuPercent', 'memoryMB', 'replicas'])
const outOfMemory = (s: CanvasService) => !!s.replicas?.some((r) => r.oomKilled)

function sameFace(a: CanvasService, b: CanvasService): boolean {
  const of = (s: CanvasService) => Object.keys(s).filter((k) => !READINGS.has(k)) as Array<keyof CanvasService>
  // The query keeps what did not change as the same object.
  return of(a).length === of(b).length && of(b).every((k) => a[k] === b[k]) && outOfMemory(a) === outOfMemory(b)
}

/** Where the window shows a card, from the map's edge that a card may come to without being under anything. */
function room(at: Point, flow: ReactFlowInstance<ServiceNodeType, ConnectionEdgeType> | null, map: HTMLElement | null) {
  if (!flow || !map) return null
  const { x, y, zoom } = flow.getViewport()
  const left = at.x * zoom + x
  const top = at.y * zoom + y
  return {
    left: left - 16,
    right: map.clientWidth - 16 - (left + NODE_WIDTH * zoom),
    top: top - 72,
    bottom: map.clientHeight - 84 - (top + CARD_WITH_VOLUME * zoom),
  }
}

function inView(at: Point, flow: ReactFlowInstance<ServiceNodeType, ConnectionEdgeType> | null, map: HTMLElement | null) {
  const r = room(at, flow, map)
  return !r || Math.min(r.left, r.right, r.top, r.bottom) >= 0
}

/** Moves the map just as far as the card needs to be seen whole. */
function bringIntoView(at: Point, flow: ReactFlowInstance<ServiceNodeType, ConnectionEdgeType> | null, map: HTMLElement | null, duration: number) {
  const r = room(at, flow, map)
  if (!r || !flow || Math.min(r.left, r.right, r.top, r.bottom) >= 0) return
  const { x, y, zoom } = flow.getViewport()
  const by = (before: number, after: number) => (before < 0 ? -before : after < 0 ? after : 0)
  void flow.setViewport({ x: x + by(r.left, r.right), y: y + by(r.top, r.bottom), zoom }, { duration })
}

/** The cards glide for a moment instead of jumping. */
function settle(map: HTMLElement | null, as = 'is-settling', ms = 320) {
  map?.classList.add(as)
  setTimeout(() => map?.classList.remove(as), ms)
}

/**
 * Where the cards stand: as the server has it, or as they were just put, until it has that too. An
 * answer that was on its way while a card was moved cannot take it back.
 */
function usePlaces(projectId: string, services: CanvasService[]) {
  const { mutateAsync } = useUpdateService(projectId)
  const [moved, setMoved] = useState<ReadonlyMap<string, Point>>(new Map())
  const arrived = services.filter(({ service: s }) => moved.get(s.id)?.x === s.canvasX && moved.get(s.id)?.y === s.canvasY)
  if (arrived.length > 0) setMoved(new Map([...moved].filter(([id]) => !arrived.some((s) => s.service.id === id))))
  const places = useMemo(
    () => layoutPositions(services.map(({ service: s }) => ({ service: { id: s.id, canvasX: moved.get(s.id)?.x ?? s.canvasX, canvasY: moved.get(s.id)?.y ?? s.canvasY } }))),
    [services, moved],
  )
  /** Puts a card down, and with it any that were only laid out here: they keep the place they are shown at. */
  const put = (id: string, at: Point) => {
    const next = new Map(places).set(id, at)
    const changed = services.map(({ service: s }) => ({ s, p: next.get(s.id)! })).filter(({ s, p }) => s.canvasX !== p.x || s.canvasY !== p.y)
    if (changed.length === 0) return
    setMoved(new Map([...moved, ...changed.map(({ s, p }) => [s.id, p] as const)]))
    for (const { s, p } of changed) {
      mutateAsync({ id: s.id, canvasX: p.x, canvasY: p.y }).catch(() => setMoved((m) => new Map([...m].filter(([other]) => other !== s.id))))
    }
  }
  return { places, put }
}

/**
 * Lays the map out again from the connections: apps above what they use, databases at the bottom.
 * The cards glide to their places, and Put Back takes them to where they were.
 */
function useArrange(projectId: string, environmentId: string, map: React.RefObject<HTMLElement | null>, fit: () => void) {
  const qc = useQueryClient()
  // The new places are read first, so the cards glide to them however long that takes.
  const show = async () => {
    const queryKey = keys.canvas(projectId, environmentId)
    const canvas = await api.canvas(projectId, environmentId).catch(() => undefined)
    await qc.cancelQueries({ queryKey, exact: true })
    settle(map.current, 'canvas-gliding', 600)
    qc.setQueryData(queryKey, canvas)
    void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
    requestAnimationFrame(fit)
  }
  return useMutation({
    mutationFn: () => api.arrangeCanvas(projectId, environmentId),
    onSuccess: async ({ before }) => {
      await show()
      toast('Arranged', {
        duration: 10_000,
        action: {
          label: 'Put Back',
          onClick: () =>
            void Promise.all(Object.entries(before).map(([id, p]) => api.updateService(id, { canvasX: p.x, canvasY: p.y })))
              .then(show)
              .catch((e: unknown) => toast.error(errorMessage(e))),
        },
      })
    },
  })
}

const DOTS: [number, number] = [GRID, GRID]
const nodeTypes: NodeTypes = { service: ServiceCard as NodeTypes[string] }
const edgeTypes: EdgeTypes = { connection: ConnectionEdge as EdgeTypes[string] }

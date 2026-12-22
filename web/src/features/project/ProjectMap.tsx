import { Link } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'
import { serviceWord } from '@/lib/status'
import type { ProjectListItem, SourceConfig } from '@/lib/types'
import { CARD_HEIGHT as CARD, CARD_WITH_VOLUME as WITH_VOLUME, layoutPositions, NODE_WIDTH } from './canvasLayout'
import { roundedPath, route, type Box } from './connectionPath'

type Preview = NonNullable<ProjectListItem['preview']>[number]

/** The largest and the smallest a name is written. */
const TYPE = [11, 9.5]
/** Room kept around the map, less on a small one, and the largest a card gets, so a single service does not fill it. */
const pad = (side: number) => Math.min(24, side * 0.12)
const MAX_SCALE = 0.4

/**
 * A project seen from afar: its services where they stand on the canvas, and the lines between them.
 * Opening the project comes closer to the same picture (experience.md, "Projects").
 */
export function ProjectMap({ projectId, services, connections }: { projectId: string; services: Preview[]; connections: ProjectListItem['connections'] }) {
  const ref = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState<{ w: number; h: number } | null>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setSize((old) => (old && old.w === el.clientWidth && old.h === el.clientHeight ? old : { w: el.clientWidth, h: el.clientHeight }))
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(el)
    return () => watch.disconnect()
  }, [])

  const map = useMemo(() => {
    if (!size || services.length === 0) return null
    const at = layoutPositions(services.map((s) => ({ service: s })))
    const boxes = services.map((s) => ({ s, ...at.get(s.id)!, w: NODE_WIDTH, h: s.volume ? WITH_VOLUME : CARD }))
    const left = Math.min(...boxes.map((b) => b.x))
    const top = Math.min(...boxes.map((b) => b.y))
    const width = Math.max(...boxes.map((b) => b.x + b.w)) - left
    const height = Math.max(...boxes.map((b) => b.y + b.h)) - top
    const scale = Math.min((size.w - pad(size.w) * 2) / width, (size.h - pad(size.h) * 2) / height, MAX_SCALE)
    const dx = (size.w - width * scale) / 2
    const dy = (size.h - height * scale) / 2
    const nodes = boxes.map((b) => ({
      service: b.s,
      box: { x: Math.round(dx + (b.x - left) * scale), y: Math.round(dy + (b.y - top) * scale), w: Math.round(b.w * scale), h: Math.round(b.h * scale) },
    }))
    // The canvas's own geometry, then made small: a line leaves a card where it does there, and goes the same way.
    const byId = new Map(boxes.map((b) => [b.s.id, b]))
    const px = (x: number) => Math.round(dx + (x - left) * scale) + 0.5
    const py = (y: number) => Math.round(dy + (y - top) * scale) + 0.5
    const used = [...new Set(connections.map((c) => c.to))]
    const lines = connections.flatMap((c) => {
      const from = byId.get(c.from)
      const to = byId.get(c.to)
      if (!from || !to) return []
      const { points } = route(from, to, boxes.filter((b) => b !== from && b !== to), used.indexOf(c.to), 0)
      return [roundedPath(points.map((p) => ({ x: px(p.x), y: py(p.y) })), 4)]
    })
    // Every card has its name, or none has: one name among many marks would look like the one that matters.
    const type = TYPE.find((t) => nodes.every(({ service, box }) => box.w >= faceOf(service, box).beside + t / 2 + Math.ceil(nameWidth(service.name, t)) + 10))
    return { nodes, lines, type }
  }, [size, services, connections])

  return (
    <div ref={ref} className="project-map relative h-full w-full overflow-hidden">
      {map && (
        <>
          <svg aria-hidden className="absolute inset-0 h-full w-full" fill="none" stroke="var(--edge)" strokeWidth={1}>
            {map.lines.map((d, i) => (
              <path key={i} d={d} className="project-map-line" />
            ))}
          </svg>
          {map.nodes.map(({ service: s, box }) => (
            <MapNode key={s.id} projectId={projectId} s={s} box={box} type={map.type} />
          ))}
        </>
      )}
      {/* Nothing yet: the place the first service will take. */}
      {services.length === 0 && (
        <span aria-hidden className="absolute top-1/2 left-1/2 flex h-[50px] w-[116px] -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-control border border-dashed border-border-strong bg-bg text-fg-subtle">
          <Plus className="size-4" />
        </span>
      )}
    </div>
  )
}

let ink: CanvasRenderingContext2D | null | undefined
/** How wide a name is, in a card's type. */
function nameWidth(name: string, size: number) {
  ink ??= document.createElement('canvas').getContext('2d')
  if (!ink) return name.length * size * 0.56
  ink.font = `500 ${size}px ${getComputedStyle(document.body).fontFamily}`
  return ink.measureText(name).width
}

/** The part of a card above its volume, where the canvas has the name, and the size of a mark beside a name: both shrink with it. */
function faceOf(s: Preview, box: Box) {
  const face = s.volume ? Math.round((box.h * CARD) / WITH_VOLUME) : box.h
  return { face, beside: Math.min(16, Math.max(12, box.w * 0.15), face * 0.68) }
}

function MapNode({ projectId, s, box, type }: { projectId: string; s: Preview; box: Box; /** How large names are written; none: the marks alone. */ type?: number }) {
  const { label: state, tone, busy } = serviceWord(s.state)
  const off = !busy && (s.state.is === 'none' || s.state.is === 'stopped')
  const { face, beside } = faceOf(s, box)
  const icon = type ? beside : Math.min(20, box.w * 0.6, face * 0.68)
  return (
    <Tooltip content={`${s.name} · ${state}`}>
      <Link
        to="/projects/$projectId"
        params={{ projectId }}
        search={{ service: s.id }}
        aria-label={`Open ${s.name}, ${state}`}
        // Tab goes from project to project, and a finger is too large for one of these: it opens the project.
        tabIndex={-1}
        className={cn(
          'is-now-edge pointer-events-auto pointer-coarse:pointer-events-none absolute overflow-visible border bg-surface transition-[border-color,box-shadow] duration-surface',
          'shadow-[0_1px_2px_rgb(0_0_0/0.06),0_4px_10px_-6px_rgb(0_0_0/0.25)] hover:shadow-[0_0_0_3px_color-mix(in_srgb,var(--fg)_12%,transparent)]',
          tone === 'danger' ? 'border-[color-mix(in_srgb,var(--danger)_65%,transparent)]' : busy ? 'border-[color-mix(in_srgb,var(--warning)_65%,transparent)]' : 'border-border-strong',
        )}
        style={{ left: box.x, top: box.y, width: box.w, height: box.h, borderRadius: Math.max(5, Math.min(9, box.h * 0.24)) }}
      >
        <span className="flex items-center justify-center" style={{ height: face - 2, gap: type && type / 2 }}>
          <span className={cn('inline-flex shrink-0', off && 'opacity-50 saturate-0')} style={{ width: icon, height: icon }}>
            <ServiceIcon
              service={{ kind: s.kind, template: s.template, icon: s.icon }}
              source={{ type: s.sourceType, repo: s.repo, image: s.image } as SourceConfig}
              size="xs"
              className="!size-full [&_img]:!size-full [&_span]:!size-full [&_svg]:!size-full"
            />
          </span>
          {type && (
            <span className={cn('leading-tight font-medium whitespace-nowrap', off ? 'text-fg-subtle' : 'text-fg')} style={{ fontSize: type }}>
              {s.name}
            </span>
          )}
        </span>
        {s.volume && <span aria-hidden className="absolute inset-x-0 bottom-0 rounded-b-[inherit] border-t border-border bg-surface-2" style={{ height: box.h - face - 1 }} />}
      </Link>
    </Tooltip>
  )
}

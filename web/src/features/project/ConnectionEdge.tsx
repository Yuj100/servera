import {
  BaseEdge,
  getSmoothStepPath,
  Position,
  useInternalNode,
  useNodes,
  type Edge,
  type EdgeProps,
  type InternalNode,
} from '@xyflow/react'
import { memo, useMemo } from 'react'
import { cn } from '@/lib/cn'
import { CARD_WITH_VOLUME, NODE_WIDTH } from './canvasLayout'
import { anchors, roundedPath, route, type Box } from './connectionPath'

/** A connection is quiet, and lit while the pointer is on a service it touches. */
export type ConnectionEdgeData = { keys: string[]; active: boolean; /** The number of the used one among all that are. */ track: number }
export type ConnectionEdgeType = Edge<ConnectionEdgeData, 'connection'>

/** Length and half-width of the arrowhead. */
const ARROW = 7
const ARROW_HALF = 4.5

function box(node: InternalNode): Box {
  const { x, y } = node.internals.positionAbsolute
  return { x, y, w: node.measured.width ?? 0, h: node.measured.height ?? 0 }
}

/** A filled triangle whose tip sits on (x, y), pointing into the side `side` of a card. */
function arrowhead(x: number, y: number, side: Position) {
  const [dx, dy] = { [Position.Top]: [0, 1], [Position.Bottom]: [0, -1], [Position.Left]: [1, 0], [Position.Right]: [-1, 0] }[side]
  const bx = x - dx * ARROW
  const by = y - dy * ARROW
  return `M ${x} ${y} L ${bx - dy * ARROW_HALF} ${by + dx * ARROW_HALF} L ${bx + dy * ARROW_HALF} ${by - dx * ARROW_HALF} Z`
}

const INTO = { [Position.Top]: [0, -ARROW], [Position.Bottom]: [0, ARROW], [Position.Left]: [-ARROW, 0], [Position.Right]: [ARROW, 0] }
const RADIUS = 12

/** The line and where its arrow points. */
function drawn(from: Box, to: Box, others: Box[], track: number) {
  const { points, end, direct } = route(from, to, others, track)
  const tip = points.at(-1)!
  const [ex, ey] = INTO[end as Position]
  // The line stops at the arrow's base; the arrow covers the rest up to the card. It is drawn from
  // there, so the dashes of lines that come in together lie on one another.
  const base = { x: tip.x + ex, y: tip.y + ey }
  if (!direct) return { path: roundedPath([base, ...points.slice(0, -1).reverse()], RADIUS), tip, end: end as Position }
  const a = anchors(from, to)
  // It bends midway between the cards, so that lines from both sides run as one.
  const sides = anchors(from, to, 0)
  const [path] = getSmoothStepPath({
    sourceX: base.x,
    sourceY: base.y,
    sourcePosition: end as Position,
    targetX: a.sx,
    targetY: a.sy,
    targetPosition: a.sp as Position,
    centerX: (sides.sx + sides.tx) / 2,
    centerY: (sides.sy + sides.ty) / 2,
    borderRadius: RADIUS,
    offset: 20,
  })
  return { path, tip, end: end as Position }
}

/**
 * A service using another: a dashed, right-angled line from the user to the used, ending in an
 * arrowhead on the used service, and never behind a third. It re-routes as cards move.
 */
export const ConnectionEdge = memo(function ConnectionEdge({ id, source, target, data }: EdgeProps<ConnectionEdgeType>) {
  const s = useInternalNode(source)
  const t = useInternalNode(target)
  const nodes = useNodes()
  const track = data?.track ?? 0
  const line = useMemo(() => {
    if (!s || !t) return null
    const others = nodes.filter((n) => n.id !== source && n.id !== target)
    return drawn(
      box(s),
      box(t),
      others.map((n) => ({ ...n.position, w: n.measured?.width ?? NODE_WIDTH, h: n.measured?.height ?? CARD_WITH_VOLUME })),
      track,
    )
  }, [s, t, nodes, source, target, track])
  if (!line || !data) return null
  const lit = data.active && 'is-active'
  const { x, y } = line.tip
  return (
    <g>
      <BaseEdge id={id} path={line.path} interactionWidth={0} className={cn('connection-line', lit)} />
      <path d={arrowhead(x, y, line.end)} style={{ transformOrigin: `${x}px ${y}px` }} className={cn('connection-arrow', lit)} />
    </g>
  )
})

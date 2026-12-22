import {
  BaseEdge,
  getSmoothStepPath,
  Position,
  useInternalNode,
  type Edge,
  type EdgeProps,
  type InternalNode,
} from '@xyflow/react'
import { memo } from 'react'
import { cn } from '@/lib/cn'
import { anchors, type Box } from './connectionPath'

/** A connection is quiet, and lit while the pointer is on a service it touches. */
export type ConnectionEdgeData = { keys: string[]; active: boolean }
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

/**
 * A service using another: a dashed, right-angled line from the user to the used, ending in an
 * arrowhead on the used service. It re-routes as cards move.
 */
export const ConnectionEdge = memo(function ConnectionEdge({ id, source, target, data }: EdgeProps<ConnectionEdgeType>) {
  const s = useInternalNode(source)
  const t = useInternalNode(target)
  if (!s || !t || !data) return null
  const [from, to] = [box(s), box(t)]
  const a = anchors(from, to)
  // It bends midway between the cards, so that lines from both sides run as one.
  const sides = anchors(from, to, 0)
  // The line stops at the arrow's base; the arrow covers the rest up to the card. It is drawn from
  // there, so the dashes of lines that come in together lie on one another.
  const [ex, ey] = { [Position.Top]: [0, -ARROW], [Position.Bottom]: [0, ARROW], [Position.Left]: [-ARROW, 0], [Position.Right]: [ARROW, 0] }[a.tp as Position]
  const [path] = getSmoothStepPath({
    sourceX: a.tx + ex,
    sourceY: a.ty + ey,
    sourcePosition: a.tp as Position,
    targetX: a.sx,
    targetY: a.sy,
    targetPosition: a.sp as Position,
    centerX: (sides.sx + sides.tx) / 2,
    centerY: (sides.sy + sides.ty) / 2,
    borderRadius: 12,
    offset: 20,
  })
  const lit = data.active && 'is-active'
  return (
    <g>
      <BaseEdge id={id} path={path} interactionWidth={0} className={cn('connection-line', lit)} />
      <path d={arrowhead(a.tx, a.ty, a.tp as Position)} style={{ transformOrigin: `${a.tx}px ${a.ty}px` }} className={cn('connection-arrow', lit)} />
    </g>
  )
})

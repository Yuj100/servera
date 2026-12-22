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

/**
 * How a connection looks: quiet when nothing is selected, lit when it touches the selected or
 * hovered service, faded when it does not.
 */
export type ConnectionState = 'idle' | 'active' | 'faded'
export type ConnectionEdgeData = { keys: string[]; state: ConnectionState }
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
  const a = anchors(box(s), box(t))
  // The line stops at the arrow's base; the arrow covers the rest up to the card.
  const [ex, ey] = { [Position.Top]: [0, -ARROW], [Position.Bottom]: [0, ARROW], [Position.Left]: [-ARROW, 0], [Position.Right]: [ARROW, 0] }[a.tp as Position]
  const [path] = getSmoothStepPath({
    sourceX: a.sx,
    sourceY: a.sy,
    sourcePosition: a.sp as Position,
    targetX: a.tx + ex,
    targetY: a.ty + ey,
    targetPosition: a.tp as Position,
    borderRadius: 5,
    offset: 20,
  })
  const active = data.state === 'active'
  const faded = data.state === 'faded'
  const color = active ? 'var(--fg)' : 'var(--edge)'

  return (
    <g className={cn('connection transition-opacity duration-panel', faded && 'opacity-[0.12]')}>
      <BaseEdge
        id={id}
        path={path}
        interactionWidth={24}
        className={cn('connection-line', active && 'is-active')}
        style={{ stroke: color, strokeWidth: active ? 1.5 : 1.25, transition: 'stroke 200ms ease-out' }}
      />
      <path d={arrowhead(a.tx, a.ty, a.tp as Position)} style={{ fill: color, transition: 'fill 200ms ease-out' }} />
    </g>
  )
})

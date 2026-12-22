import { useContext, useLayoutEffect, useRef } from 'react'
import { CARD_HEIGHT, NODE_WIDTH } from './canvasLayout'
import type { Moment } from './deployMoment'
import { MapContext } from './mapContext'

/** The card's edge, a hair outside it, drawn against the clock: a dash that starts at the light's head
    then has its tail behind it. Its length counts as 1. */
const EDGE = (() => {
  const [l, t, r, b, c] = [-1, -1, NODE_WIDTH + 1, CARD_HEIGHT + 1, 21]
  return `M${l + c} ${t}A${c} ${c} 0 0 0 ${l} ${t + c}V${b - c}A${c} ${c} 0 0 0 ${l + c} ${b}H${r - c}A${c} ${c} 0 0 0 ${r} ${b - c}V${t + c}A${c} ${c} 0 0 0 ${r - c} ${t}Z`
})()

const TAIL = 0.3
const LAP = 2800

/**
 * A line cannot fade along its length, so the light is many: each shorter and further back than the one
 * below it, adding a little strength. Together they rise softly at the head and trail off behind it.
 */
const rays = (lines: number) =>
  Array.from({ length: lines }, (_, i) => {
    const strength = (i + 0.5) / lines
    const start = 0.014 * strength
    const length = TAIL * (1 - strength ** 0.6)
    return { dash: `0 ${start} ${length} ${1 - start - length}`, opacity: 0.96 / (lines - 0.96 * i) }
  })
const fine = rays(20)
/** From further away, and with many at once: a third of the work, and the same light. */
const plain = rays(7)

/**
 * A deploy on its card (experience.md, "Ship"): an amber light travels around the edge at one speed.
 * When it is live, green runs on from the light's head once around until the ring is closed; when it
 * fails the light comes to rest where it is, in red; held back, it stays amber.
 */
export function DeployRing({ phase }: { phase: Moment['phase'] }) {
  const { many } = useContext(MapContext)
  const ring = useRef<SVGSVGElement>(null)
  const travelling = useRef<SVGGElement>(null)
  const closing = useRef<SVGPathElement>(null)
  // What the end is made of. Each goes on from the one before, so none is taken back until the next deploy.
  const ends = useRef<Animation[]>([])

  useLayoutEffect(() => {
    const g = travelling.current
    if (!g || !ring.current || !closing.current) return
    if (phase === 'work') {
      ends.current.forEach((a) => a.cancel())
      ends.current = []
      g.getAnimations().forEach((lap) => lap.play())
      return
    }
    const at = parseFloat(getComputedStyle(g).strokeDashoffset) || 0
    g.getAnimations().forEach((lap) => lap.pause())
    const play = (el: Element, frames: Keyframe[], timing: KeyframeAnimationOptions) => ends.current.push(el.animate(frames, { fill: 'forwards', ...timing }))
    if (phase === 'live') {
      play(g, [{ opacity: 0 }], { duration: 260, easing: 'ease-out' })
      // It leaves as fast as the light travelled, and arrives gently.
      play(
        closing.current,
        [
          { opacity: 1, strokeDasharray: '0 1', strokeDashoffset: at },
          { opacity: 1, strokeDasharray: '1 0', strokeDashoffset: at + 1 },
        ],
        { duration: 720, easing: 'cubic-bezier(0.45, 0.14, 0.2, 1)' },
      )
      play(ring.current, [{ opacity: 0 }], { duration: 700, delay: 1800, easing: 'ease-in-out' })
    } else if (phase === 'failed' || phase === 'held') {
      const rest = 360
      play(g, [{ strokeDashoffset: at }, { strokeDashoffset: at + rest / LAP / 2 }], { duration: rest, easing: 'cubic-bezier(0.33, 0.66, 0.66, 1)' })
      play(ring.current, [{ opacity: 0 }], { duration: 600, delay: 4200, easing: 'ease-in-out' })
    } else {
      play(ring.current, [{ opacity: 0 }], { duration: 300 })
    }
  }, [phase])

  return (
    <svg ref={ring} aria-hidden data-phase={phase} viewBox={`0 0 ${NODE_WIDTH} ${CARD_HEIGHT}`} className="deploy-ring">
      <g ref={travelling} className="deploy-light" style={{ animationDuration: `${LAP}ms`, animationDelay: `${-0.42 * LAP}ms` }}>
        {(many ? plain : fine).map((l) => (
          <path key={l.dash} d={EDGE} pathLength={1} strokeDasharray={l.dash} opacity={l.opacity} />
        ))}
      </g>
      <path ref={closing} d={EDGE} pathLength={1} opacity={0} className="deploy-closing" />
    </svg>
  )
}

import { MARK_SPINE } from '@/app/mark'

/** Where the mark stands in the window: its centre, and how many pixels a unit of its 32-unit box has. */
export interface View {
  x: number
  y: number
  unit: number
}

export interface Box {
  left: number
  top: number
  right: number
  bottom: number
}

/** The middle of the mark's box, and its circle's radius (brand/source/mark.py). */
export const MARK_MIDDLE = 16
export const MARK_RADIUS = 12.4

const clamp = (v: number, min = 0, max = 1) => Math.min(max, Math.max(min, v))
export const mix = (a: number, b: number, t: number) => a + (b - a) * t
/** 0 up to `from`, 1 from `to` on, without a corner between. */
export function smooth(from: number, to: number, v: number) {
  const t = clamp((v - from) / (to - from))
  return t * t * (3 - 2 * t)
}

/**
 * The mark as someone sees it who stands on its road. A wide window shows the lower bend, which leaves
 * room for a form in the middle and curves around it; a narrow one, where the form covers the road's
 * width, is further away, so that the upper bend shows above the form.
 */
export function roadView(width: number, height: number): View {
  const wide = smooth(480, 900, width)
  const unit = mix(Math.max(38, width / 9.8), Math.max(102, width / 19), wide)
  const at = { x: mix(16.6, 18, wide), y: mix(18.4, 20.3, wide) }
  return { x: width / 2 - (at.x - MARK_MIDDLE) * unit, y: height / 2 - (at.y - MARK_MIDDLE) * unit, unit }
}

/** The road without the long step on past each end. */
const LINE = MARK_SPINE.slice(1, -1)

/** A place on the road, from 0 where you stand to 1 where it goes, in the window. */
export function onRoad(along: number, view: View): { x: number; y: number } {
  const at = clamp(along) * (LINE.length - 1)
  const i = Math.min(Math.floor(at), LINE.length - 2)
  const [a, b] = [LINE[i], LINE[i + 1]]
  return {
    x: view.x + (mix(a[0], b[0], at - i) - MARK_MIDDLE) * view.unit,
    y: view.y + (mix(a[1], b[1], at - i) - MARK_MIDDLE) * view.unit,
  }
}

/** Where the road, which climbs all the way, passes this height of the window: from 0 to 1 as in `onRoad`. */
export function roadAt(y: number, view: View): number {
  let [below, above] = [0, 1]
  for (let i = 0; i < 16; i++) {
    const middle = (below + above) / 2
    if (onRoad(middle, view).y > y) below = middle
    else above = middle
  }
  return below
}

/** How long the light takes to come up the road when a page opens, in seconds. */
export const ARRIVAL = 1.8
/** How long it takes to and fro after that. */
const SWAY = 32

/**
 * Where the light is, `seconds` after the page opened: it comes up the road from where you stand to near
 * the top of the window, where it shows both banks, and from there goes slowly down a little and up again.
 */
export function lightAlong(seconds: number, view: View, height: number): number {
  const top = roadAt(height * 0.06, view)
  if (seconds < ARRIVAL) return mix(top, 0, (1 - clamp(seconds / ARRIVAL)) ** 3)
  return mix(top, roadAt(height * 0.32, view), (1 - Math.cos(((seconds - ARRIVAL) / SWAY) * 2 * Math.PI)) / 2)
}

/** How far it shines, in pixels: across the road to both banks, and further in a wide window. */
export const lightReach = (width: number, view: View) => Math.min(460, Math.max(190, width * 0.21, view.unit * 3))

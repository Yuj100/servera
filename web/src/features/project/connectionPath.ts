// Where the line between two services runs. Shared by the canvas (ConnectionEdge) and the small maps
// on the projects page (ProjectMap), so both draw a project the same way.

/** Space between a card and the start of a line; the arrow's tip touches the card it points at. */
const GAP = 4
export type Box = { x: number; y: number; w: number; h: number }

/**
 * Where a point on a side goes: as close to `toward` as the side allows, kept away from the
 * corners (a quarter of the side, at least 20 px), so lines leave cards cleanly.
 */
function slide(start: number, length: number, toward: number) {
  const margin = Math.min(Math.max(length * 0.25, 20), length / 2)
  return Math.min(Math.max(toward, start + margin), start + length - margin)
}

export type Side = 'left' | 'right' | 'top' | 'bottom'
type Anchors = { sx: number; sy: number; sp: Side; tx: number; ty: number; tp: Side }

/**
 * Where a line leaves and enters (as on Railway): the sides that face each other, whichever gap
 * between the cards is wider deciding horizontal or vertical. Along those sides the ends slide
 * toward each other: cards side by side get a straight line across their common span, cards
 * offset get ends near the corner closest to the other card. Everything follows a drag.
 */
export function anchors(s: Box, t: Box, gap = GAP): Anchors {
  const sc = { x: s.x + s.w / 2, y: s.y + s.h / 2 }
  const tc = { x: t.x + t.w / 2, y: t.y + t.h / 2 }
  const hGap = Math.abs(tc.x - sc.x) - (s.w + t.w) / 2
  const vGap = Math.abs(tc.y - sc.y) - (s.h + t.h) / 2
  if (hGap >= vGap) {
    const right = tc.x >= sc.x
    // Shared vertical span: one straight line through its middle.
    const top = Math.max(s.y, t.y)
    const bottom = Math.min(s.y + s.h, t.y + t.h)
    const shared = bottom - top >= 24 ? (top + bottom) / 2 : null
    return {
      sx: right ? s.x + s.w + gap : s.x - gap,
      sy: shared ?? slide(s.y, s.h, tc.y),
      sp: right ? 'right' : 'left',
      tx: right ? t.x : t.x + t.w,
      ty: shared ?? slide(t.y, t.h, sc.y),
      tp: right ? 'left' : 'right',
    }
  }
  const down = tc.y >= sc.y
  const left = Math.max(s.x, t.x)
  const right = Math.min(s.x + s.w, t.x + t.w)
  const shared = right - left >= 24 ? (left + right) / 2 : null
  return {
    sx: shared ?? slide(s.x, s.w, tc.x),
    sy: down ? s.y + s.h + gap : s.y - gap,
    sp: down ? 'bottom' : 'top',
    tx: shared ?? slide(t.x, t.w, sc.x),
    ty: down ? t.y : t.y + t.h,
    tp: down ? 'top' : 'bottom',
  }
}

/** A right-angled line between two anchors with rounded corners, for a map without React Flow. */
export function stepPath({ sx, sy, sp, tx, ty }: Anchors, radius: number): string {
  const across = sp === 'left' || sp === 'right'
  if (across ? Math.abs(sy - ty) < 0.5 : Math.abs(sx - tx) < 0.5) return `M${sx} ${sy}L${tx} ${ty}`
  if (across) {
    const mid = (sx + tx) / 2
    const r = Math.min(radius, Math.abs(mid - sx), Math.abs(ty - sy) / 2)
    const dx = Math.sign(tx - sx)
    const dy = Math.sign(ty - sy)
    return `M${sx} ${sy}H${mid - r * dx}Q${mid} ${sy} ${mid} ${sy + r * dy}V${ty - r * dy}Q${mid} ${ty} ${mid + r * dx} ${ty}H${tx}`
  }
  const mid = (sy + ty) / 2
  const r = Math.min(radius, Math.abs(mid - sy), Math.abs(tx - sx) / 2)
  const dx = Math.sign(tx - sx)
  const dy = Math.sign(ty - sy)
  return `M${sx} ${sy}V${mid - r * dy}Q${sx} ${mid} ${sx + r * dx} ${mid}H${tx - r * dx}Q${tx} ${mid} ${tx} ${mid + r * dy}V${ty}`
}

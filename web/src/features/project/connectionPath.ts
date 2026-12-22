// Where the line between two services runs. Shared by the canvas (ConnectionEdge) and the small maps
// on the projects page (ProjectMap), so both draw a project the same way.

/** Space between a card and the start of a line; the arrow's tip touches the card it points at. */
const GAP = 4
export type Box = { x: number; y: number; w: number; h: number }
export type Point = { x: number; y: number }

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

/** The corners of the line between two anchors: straight, or turning midway between the cards. */
function corners({ sx, sy, sp, tx, ty }: Anchors, mid: Point): Point[] {
  const across = sp === 'left' || sp === 'right'
  const [s, t] = [{ x: sx, y: sy }, { x: tx, y: ty }]
  if (across ? Math.abs(sy - ty) < 0.5 : Math.abs(sx - tx) < 0.5) return [s, t]
  return across ? [s, { x: mid.x, y: sy }, { x: mid.x, y: ty }, t] : [s, { x: sx, y: mid.y }, { x: tx, y: mid.y }, t]
}

/**
 * Where a line from one card to another runs, corner by corner. It is the direct one unless that would
 * run behind a card it has nothing to do with: a line that comes out from under a card reads as that
 * card's. Then it goes around, through the lanes between the cards, on a track of its own: those to one
 * card (`track`, its number among the cards that are used) run as one, and beside those to another.
 */
export function route(s: Box, t: Box, others: Box[], track: number, gap = GAP): { points: Point[]; end: Side; direct: boolean } {
  const a = anchors(s, t, gap)
  const sides = anchors(s, t, 0)
  const points = corners(a, { x: (sides.sx + sides.tx) / 2, y: (sides.sy + sides.ty) / 2 })
  const direct = { points, end: a.tp, direct: true }
  if (!points.some((p, i) => i > 0 && others.some((b) => crosses(points[i - 1], p, b)))) return direct
  const around = detour(s, t, others, TRACKS[track % TRACKS.length], gap)
  return around ? { ...around, direct: false } : direct
}

/** The room a line keeps from a card it goes around. */
const CLEAR = 8

/** Whether a straight piece of a line runs over a card, or closer to it than it should. */
function crosses(a: Point, b: Point, box: Box, clear = CLEAR) {
  return (
    Math.max(a.x, b.x) > box.x - clear && Math.min(a.x, b.x) < box.x + box.w + clear && Math.max(a.y, b.y) > box.y - clear && Math.min(a.y, b.y) < box.y + box.h + clear
  )
}

/** How far from the middle of a lane its tracks are. The middle is the direct lines'. */
const TRACKS = [-8, 8, -16, 16]

/** A track in every lane between the edges of the cards, as far as the lane has room, and in one on the outside of them all. */
function lanes(edges: number[], off: number) {
  const at = [...new Set(edges)].sort((a, b) => a - b)
  const within = at.flatMap((e, i) => {
    const room = i > 0 ? (e - at[i - 1]) / 2 - CLEAR : 0
    return room > 0 ? [(e + at[i - 1]) / 2 + Math.max(-room, Math.min(room, off))] : []
  })
  return [at[0] - 28 + off, ...within, at.at(-1)! + 28 + off]
}

/** How much further a line goes rather than turn once more. */
const TURN = 80

const OUT: Record<Side, Point> = { left: { x: -1, y: 0 }, right: { x: 1, y: 0 }, top: { x: 0, y: -1 }, bottom: { x: 0, y: 1 } }

/** The shortest way with the fewest turns from a side of one card to a side of the other, between all the rest. */
function detour(s: Box, t: Box, others: Box[], off: number, gap: number): { points: Point[]; end: Side } | undefined {
  const cards = [s, t, ...others]
  const middle = (b: Box) => ({ x: b.x + b.w / 2, y: b.y + b.h / 2 })
  const [from, to] = [middle(s), middle(t)]
  const xs = [...new Set([...lanes(cards.flatMap((b) => [b.x, b.x + b.w]), off), from.x, to.x])].sort((a, b) => a - b)
  const ys = [...new Set([...lanes(cards.flatMap((b) => [b.y, b.y + b.h]), off), from.y, to.y])].sort((a, b) => a - b)
  /** Where the lanes are first met on the way straight out of a card's side. */
  const doors = (b: Box, off: number) => {
    const m = middle(b)
    return (Object.keys(OUT) as Side[]).flatMap((side) => {
      const { x: dx, y: dy } = OUT[side]
      const at = { x: m.x + dx * (b.w / 2 + off), y: m.y + dy * (b.h / 2 + off) }
      const i = dx ? (dx > 0 ? xs.findIndex((x) => x > at.x) : xs.findLastIndex((x) => x < at.x)) : xs.indexOf(m.x)
      const j = dy ? (dy > 0 ? ys.findIndex((y) => y > at.y) : ys.findLastIndex((y) => y < at.y)) : ys.indexOf(m.y)
      if (i < 0 || j < 0) return []
      const lane = { x: xs[i], y: ys[j] }
      const free = !cards.some((c) => c !== b && crosses(at, lane, c))
      return free ? [{ side, at, i, j, flat: dx !== 0, far: Math.abs(lane.x - at.x) + Math.abs(lane.y - at.y) }] : []
    })
  }
  const starts = doors(s, gap)
  const ends = doors(t, 0)
  // Dijkstra over the crossings of the lanes, each once for coming along and once for coming down.
  const id = (i: number, j: number, flat: boolean) => (i * ys.length + j) * 2 + (flat ? 1 : 0)
  const cost = new Map<number, number>()
  const before = new Map<number, number>()
  const open = new Set<number>()
  const reach = (n: number, c: number, by?: number) => {
    if (c >= (cost.get(n) ?? Infinity)) return
    cost.set(n, c)
    if (by === undefined) before.delete(n)
    else before.set(n, by)
    open.add(n)
  }
  for (const d of starts) reach(id(d.i, d.j, d.flat), d.far)
  let best: { total: number; at: number; end: (typeof ends)[number] } | undefined
  while (open.size > 0) {
    let n = -1
    for (const o of open) if (n < 0 || cost.get(o)! < cost.get(n)!) n = o
    const c = cost.get(n)!
    if (best && c >= best.total) break
    open.delete(n)
    const flat = n % 2 === 1
    const i = Math.floor(n / 2 / ys.length)
    const j = Math.floor(n / 2) % ys.length
    const here = { x: xs[i], y: ys[j] }
    for (const e of ends) {
      const total = c + e.far + (e.flat === flat ? 0 : TURN)
      if (e.i === i && e.j === j && total < (best?.total ?? Infinity)) best = { total, at: n, end: e }
    }
    for (const [di, dj] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
      const next = { x: xs[i + di], y: ys[j + dj] }
      if (next.x === undefined || next.y === undefined || cards.some((b) => crosses(here, next, b))) continue
      reach(id(i + di, j + dj, di !== 0), c + Math.abs(next.x - here.x) + Math.abs(next.y - here.y) + ((di !== 0) === flat ? 0 : TURN), n)
    }
  }
  if (!best) return undefined
  const way: Point[] = [best.end.at]
  let first = best.at
  for (let n: number | undefined = best.at; n !== undefined; n = before.get(n)) {
    way.unshift({ x: xs[Math.floor(n / 2 / ys.length)], y: ys[Math.floor(n / 2) % ys.length] })
    first = n
  }
  way.unshift(starts.find((d) => id(d.i, d.j, d.flat) === first)!.at)
  // Only where it turns is a corner.
  const points = way.filter((p, k) => k === 0 || k === way.length - 1 || !((way[k - 1].x === p.x && p.x === way[k + 1].x) || (way[k - 1].y === p.y && p.y === way[k + 1].y)))
  return { points, end: best.end.side }
}

/** A line through its corners, each of them round. */
export function roundedPath(points: Point[], radius: number): string {
  const [first, ...rest] = points
  let d = `M${first.x} ${first.y}`
  rest.forEach((p, i) => {
    const before = points[i]
    const next = rest[i + 1]
    if (!next) return void (d += `L${p.x} ${p.y}`)
    const [a, b] = [Math.hypot(p.x - before.x, p.y - before.y), Math.hypot(next.x - p.x, next.y - p.y)]
    // Two turns share what is between them.
    const r = Math.min(radius, i > 0 ? a / 2 : a, i < rest.length - 2 ? b / 2 : b)
    const towards = (q: Point, length: number) => (length ? `${p.x + ((q.x - p.x) * r) / length} ${p.y + ((q.y - p.y) * r) / length}` : `${p.x} ${p.y}`)
    d += `L${towards(before, a)}Q${p.x} ${p.y} ${towards(next, b)}`
  })
  return d
}

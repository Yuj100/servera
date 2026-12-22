import type { CanvasService } from '@/lib/types'

export type Point = { x: number; y: number }

/** The ground's dots, which cards stand on. */
export const GRID = 20
export const NODE_WIDTH = 280
/** Height of a card, and of one with its volume under it. */
export const CARD_HEIGHT = 80
export const CARD_WITH_VOLUME = 113

/** As the server lays them out (layout.go). */
const COLUMN = 360
const ROW = 180
const COLUMNS = 4

/** Two cards, whatever hangs under them, with at least a dot between them. */
const overlap = (a: Point, b: Point) => Math.abs(a.x - b.x) < NODE_WIDTH + GRID && Math.abs(a.y - b.y) < CARD_WITH_VOLUME + GRID

/**
 * Positions for services that were never placed: services stacked on the same spot (for
 * example all at 0,0 after an API-created project) are spread onto a grid client-side.
 * Nothing is persisted until the user drags a card.
 */
export function layoutPositions(items: Array<{ service: Pick<CanvasService['service'], 'id' | 'canvasX' | 'canvasY'> }>): Map<string, Point> {
  const out = new Map<string, Point>()
  const taken = new Set<string>()
  const key = (x: number, y: number) => `${Math.round(x)}:${Math.round(y)}`
  let slot = 0
  for (const it of items) {
    let { canvasX: x, canvasY: y } = it.service
    if (taken.has(key(x, y))) {
      do {
        x = (slot % COLUMNS) * COLUMN
        y = Math.floor(slot / COLUMNS) * ROW
        slot++
      } while (taken.has(key(x, y)))
    }
    taken.add(key(x, y))
    out.set(it.service.id, { x, y })
  }
  return separate(out)
}

/** Cards placed when they were smaller can overlap now: the lower one moves down, on screen only. */
function separate(pos: Map<string, Point>): Map<string, Point> {
  const order = [...pos.entries()].sort((a, b) => a[1].y - b[1].y || a[1].x - b[1].x)
  const placed: Point[] = []
  const out = new Map<string, Point>()
  for (const [id, p] of order) {
    const q = { ...p }
    for (let guard = 0; guard < 50 && placed.some((o) => overlap(o, q)); guard++) q.y += GRID
    placed.push(q)
    out.set(id, q)
  }
  return out
}

/** Where a card that was let go comes to rest: there, or the nearest free place beside what is there already. */
export function restingPlace(at: Point, others: Point[]): Point {
  const near = others.filter((o) => Math.abs(o.x - at.x) < 3 * COLUMN && Math.abs(o.y - at.y) < 3 * ROW)
  const free = (p: Point) => !near.some((o) => overlap(o, p))
  if (free(at)) return at
  let best = at
  let least = Infinity
  for (let x = -COLUMN; x <= COLUMN; x += GRID) {
    for (let y = -ROW; y <= ROW; y += GRID) {
      const far = Math.hypot(x, y)
      const p = { x: at.x + x, y: at.y + y }
      if (far < least && free(p)) [best, least] = [p, far]
    }
  }
  return best
}

/**
 * Where newly created services go: the first free places, read from the top left, on a map as wide as it
 * is or four cards wide. Beside the last one it would only grow into a line too long to read.
 */
export function freePlaces(items: Array<{ service: Pick<CanvasService['service'], 'id' | 'canvasX' | 'canvasY'> }>, count: number): Point[] {
  const taken = [...layoutPositions(items).values()]
  const left = taken.length ? Math.min(...taken.map((p) => p.x)) : 0
  const top = taken.length ? Math.min(...taken.map((p) => p.y)) : 0
  const right = Math.max(left + (COLUMNS - 1) * COLUMN, ...taken.map((p) => p.x))
  const free: Point[] = []
  for (let y = top; free.length < count; y += ROW) {
    for (let x = left; x <= right && free.length < count; x += COLUMN) {
      const place = { x, y }
      if (!taken.some((o) => overlap(o, place))) free.push(place)
    }
  }
  return free
}

import { CARD_HEIGHT } from './canvasLayout'

// Moving over the map without a mouse: Tab goes through the cards as they are read, an arrow to the
// one that stands that way.

export type Placed = { id: string; x: number; y: number }

const steps: Record<string, [x: number, y: number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
}

export const isArrow = (key: string) => key in steps

/** Row by row from the top, each from the left. Cards less than half a card apart stand in one row. */
export function readingOrder<T extends Placed>(cards: T[]): T[] {
  const rows: T[][] = []
  for (const c of [...cards].sort((a, b) => a.y - b.y || a.x - b.x)) {
    const row = rows.at(-1)
    if (row && c.y - row[0].y < CARD_HEIGHT / 2) row.push(c)
    else rows.push([c])
  }
  return rows.flatMap((row) => row.sort((a, b) => a.x - b.x))
}

/**
 * The card an arrow leads to from `from`: the nearest that way, one straight ahead before one off to
 * the side. Left and right stay near the row; up and down take whatever the next row has.
 */
export function cardTowards(cards: Placed[], from: string, key: string): string | undefined {
  const here = cards.find((c) => c.id === from)
  const [sx, sy] = steps[key] ?? [0, 0]
  if (!here || (!sx && !sy)) return undefined
  let best: { id: string; cost: number } | undefined
  for (const c of readingOrder(cards)) {
    const [dx, dy] = [c.x - here.x, c.y - here.y]
    const ahead = dx * sx + dy * sy
    const aside = Math.abs(sx ? dy : dx)
    if (sx ? ahead <= 0 || aside > ahead : ahead < CARD_HEIGHT / 2) continue
    const cost = ahead + 2 * aside
    if (!best || cost < best.cost) best = { id: c.id, cost }
  }
  return best?.id
}

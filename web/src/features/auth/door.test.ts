import { expect, test } from 'vitest'
import { MARK_RADIUS, roadView } from '@/components/markRoad'
import { stepBack } from './door'

const LOGO = { x: 36, y: 28, unit: 28 / 32 }

test('the mark leaves from where it stands and lands exactly in the bar', () => {
  for (const [width, height] of [[390, 844], [1440, 900], [2200, 1300]]) {
    const from = roadView(width, height)
    const start = stepBack(0, from, LOGO, width, height)
    expect(start.view.x).toBeCloseTo(from.x, 6)
    expect(start.view.y).toBeCloseTo(from.y, 6)
    expect(start.view.unit).toBeCloseTo(from.unit, 6)
    expect(start).toMatchObject({ solid: 0, mark: 0, dots: 1, ground: 1 })
    const end = stepBack(1, from, LOGO, width, height)
    expect(end.view.x).toBeCloseTo(LOGO.x, 6)
    expect(end.view.y).toBeCloseTo(LOGO.y, 6)
    expect(end.view.unit).toBeCloseTo(LOGO.unit, 6)
    expect(end).toMatchObject({ solid: 1, mark: 1, dots: 0, ground: 0 })
  }
})

test('the page appears only when the whole mark stands in the window', () => {
  for (const [width, height] of [[390, 844], [1440, 900], [2200, 1300]]) {
    const from = roadView(width, height)
    let unit = from.unit
    for (let t = 0; t <= 1; t += 0.01) {
      const { view, mark, ground } = stepBack(t, from, LOGO, width, height)
      // It only ever gets smaller.
      expect(view.unit).toBeLessThanOrEqual(unit + 1e-9)
      unit = view.unit
      if (ground === 1) continue
      const r = MARK_RADIUS * view.unit
      expect(mark).toBeGreaterThan(0.8)
      expect(view.x - r).toBeGreaterThan(0)
      expect(view.y - r).toBeGreaterThan(0)
      expect(view.x + r).toBeLessThan(width)
      expect(view.y + r).toBeLessThan(height)
    }
  }
})

test('the mark comes to its place from below, not across the name beside it', () => {
  for (const [width, height] of [[390, 844], [820, 1180], [1440, 900], [2200, 1300]]) {
    const from = roadView(width, height)
    for (let t = 0.5; t <= 1; t += 0.005) {
      const { view } = stepBack(t, from, LOGO, width, height)
      const r = MARK_RADIUS * view.unit
      const besideTheName = Math.abs(view.y - LOGO.y) < r + 10
      if (besideTheName) expect(view.x + r).toBeLessThan(LOGO.x + 20)
    }
  }
})

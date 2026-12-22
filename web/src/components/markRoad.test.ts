import { expect, test } from 'vitest'
import { MARK_SPINE } from '@/app/mark'
import { ARRIVAL, lightAlong, lightReach, MARK_MIDDLE, MARK_RADIUS, onRoad, roadAt, roadView } from './markRoad'

const WINDOWS = [[390, 844], [390, 660], [844, 390], [640, 900], [820, 1180], [1024, 700], [1440, 900], [2200, 1300], [2560, 1080]] as const

test('the road climbs through the mark, from its foot to its top', () => {
  const mark = { x: MARK_MIDDLE, y: MARK_MIDDLE, unit: 1 }
  const ys = Array.from({ length: 41 }, (_, i) => onRoad(i / 40, mark).y)
  expect(ys.every((y, i) => i === 0 || y < ys[i - 1])).toBe(true)
  expect(ys[0]).toBeGreaterThan(MARK_MIDDLE + MARK_RADIUS * 0.6)
  expect(ys[40]).toBeLessThan(MARK_MIDDLE - MARK_RADIUS * 0.6)
})

test('the light rests in the window, whatever its shape', () => {
  for (const [width, height] of WINDOWS) {
    const view = roadView(width, height)
    for (let s = ARRIVAL; s < 60; s += 0.5) {
      const at = onRoad(lightAlong(s, view, height), view)
      expect(at.x).toBeGreaterThan(0)
      expect(at.x).toBeLessThan(width)
      expect(at.y / height).toBeGreaterThan(0.05)
      expect(at.y / height).toBeLessThan(0.33)
    }
  }
})

test('the light shows both banks, whatever the shape of the window', () => {
  for (const [width, height] of WINDOWS) {
    const view = roadView(width, height)
    for (let s = ARRIVAL; s < 60; s += 0.5) {
      const at = onRoad(lightAlong(s, view, height), view)
      const away = ([x, y]: readonly number[]) => Math.hypot(view.x + (x - MARK_MIDDLE) * view.unit - at.x, view.y + (y - MARK_MIDDLE) * view.unit - at.y)
      const half = [...MARK_SPINE].sort((a, b) => away(a) - away(b))[0][2] * view.unit
      expect(Math.exp(-((half / lightReach(width, view)) ** 2))).toBeGreaterThan(0.5)
    }
  }
})

test('the light arrives without a jump and never goes faster than a walk', () => {
  const view = roadView(1440, 900)
  const at = (s: number) => onRoad(lightAlong(s, view, 900), view)
  expect(lightAlong(0, view, 900)).toBe(0)
  const [before, after] = [at(ARRIVAL - 0.001), at(ARRIVAL + 0.001)]
  expect(Math.hypot(before.x - after.x, before.y - after.y)).toBeLessThan(1)
  for (let s = ARRIVAL; s < 60; s += 1 / 30) {
    const [a, b] = [at(s), at(s + 1 / 30)]
    expect(Math.hypot(a.x - b.x, a.y - b.y) * 30).toBeLessThan(60)
  }
})

test('the place on the road at a height of the window', () => {
  const view = roadView(1440, 900)
  expect(onRoad(roadAt(300, view), view).y).toBeCloseTo(300, 0)
})

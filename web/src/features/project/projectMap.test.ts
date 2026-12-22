import { expect, it } from 'vitest'
import type { SeriesResult } from '@/lib/types'
import { roundedPath, route, type Box } from './connectionPath'
import { pulses } from './pulse'

const card = (x: number, y: number) => ({ x, y, w: 292, h: 126 })
const path = (s: Box, t: Box) => roundedPath(route(s, t, [], 0, 0).points, 4)

it('draws a straight line between cards that face each other', () => {
  expect(path(card(0, 0), card(0, 300))).toBe('M146 126L146 300')
  expect(path(card(0, 0), card(400, 0))).toBe('M292 63L400 63')
})

it('turns twice, with round corners, between cards that are offset', () => {
  const d = path(card(0, 0), card(600, 500))
  expect(d.match(/Q/g)).toHaveLength(2)
  expect(d.startsWith('M')).toBe(true)
  expect(d).not.toContain('NaN')
})

/** Whether a line runs over a card. */
const over = (points: Array<{ x: number; y: number }>, b: Box) =>
  points.some((p, i) => {
    const q = points[i - 1]
    return i > 0 && Math.max(p.x, q.x) > b.x && Math.min(p.x, q.x) < b.x + b.w && Math.max(p.y, q.y) > b.y && Math.min(p.y, q.y) < b.y + b.h
  })

it('goes around a card that stands in the way, and touches none', () => {
  const small = (x: number, y: number) => ({ x, y, w: 280, h: 80 })
  const cases: Array<[Box, Box, Box[]]> = [
    // Beside each other, with one between them.
    [small(0, 0), small(720, 0), [small(360, 0)]],
    // Above each other, with one between them.
    [small(0, 0), small(0, 360), [small(0, 180)]],
    // The map of the finding: the direct line turns under the card beside.
    [small(360, 180), small(960, 320), [small(0, 0), small(360, 0), small(720, 0), small(1080, 0), small(0, 180), small(720, 180), small(1080, 180)]],
  ]
  for (const [s, t, others] of cases) {
    const { points, direct } = route(s, t, others, 0, 0)
    expect(direct).toBe(false)
    for (const b of [s, t, ...others]) expect(over(points, b)).toBe(false)
    // Every piece is level or upright.
    points.forEach((p, i) => i > 0 && expect(p.x === points[i - 1].x || p.y === points[i - 1].y).toBe(true))
  }
})

it('keeps the lines to one card apart from those to another', () => {
  // Three beside each other over three: the first uses the third, the second what is under the one below it.
  const [web, api, worker, a, b, c] = [card(0, 0), card(360, 0), card(720, 0), card(0, 180), card(360, 180), card(360, 360)]
  const one = route(web, worker, [api, a, b, c], 0).points
  const other = route(api, c, [web, worker, a, b], 1).points
  const upright = (points: Array<{ x: number; y: number }>) => points.flatMap((p, i) => (i > 0 && points[i - 1].x === p.x ? [p.x] : []))
  expect(upright(one).filter((x) => upright(other).includes(x))).toEqual([])
})

it('takes the direct line where nothing is in the way, and where nothing else is possible', () => {
  expect(route(card(0, 0), card(600, 500), [card(0, 900)], 0).direct).toBe(true)
  const walls = [card(0, -130), card(0, 130), card(-296, 0), card(296, 0)]
  expect(route(card(0, 0), card(900, 0), walls, 0).direct).toBe(true)
})

const series = (values: Array<number | null>): SeriesResult => ({
  metric: 'requests',
  since: '',
  step: '1m0s',
  times: [],
  warnings: [],
  series: [{ id: 'a', name: 'a', values }],
})

it('shows the requests of the last hour without the minute still running', () => {
  expect(pulses(series([30, null, 30, 2])).get('a')).toEqual([30, 0, 30])
})

it('says nothing of a service that answered none', () => {
  expect(pulses(series([0, 0, null, 5])).size).toBe(0)
  expect(pulses(undefined).size).toBe(0)
})

import { expect, it } from 'vitest'
import type { SeriesResult } from '@/lib/types'
import { anchors, stepPath } from './connectionPath'
import { pulses } from './pulse'

const card = (x: number, y: number) => ({ x, y, w: 292, h: 126 })

it('draws a straight line between cards that face each other', () => {
  expect(stepPath(anchors(card(0, 0), card(0, 300), 0), 4)).toBe('M146 126L146 300')
  expect(stepPath(anchors(card(0, 0), card(400, 0), 0), 4)).toBe('M292 63L400 63')
})

it('turns twice, with round corners, between cards that are offset', () => {
  const d = stepPath(anchors(card(0, 0), card(600, 500), 0), 4)
  expect(d.match(/Q/g)).toHaveLength(2)
  expect(d.startsWith('M')).toBe(true)
  expect(d).not.toContain('NaN')
})

const series = (metric: 'requests' | 'cpu', values: Array<number | null>): SeriesResult => ({
  metric,
  since: '',
  step: '1m0s',
  times: [],
  warnings: [],
  series: [{ id: 'a', name: 'a', values }],
})

it('shows requests where a service answers any, without the minute still running', () => {
  const p = pulses(series('requests', [30, 30, 30, 30, 30, 2]), series('cpu', [0.1, 0.1])).get('a')
  expect(p).toMatchObject({ kind: 'requests', now: '30/min' })
  expect(p?.values).toHaveLength(5)
})

it('falls back to CPU, and says nothing of a service without samples', () => {
  expect(pulses(series('requests', [0, 0, 0]), series('cpu', [0.02, 0.02, 0.02])).get('a')).toMatchObject({ kind: 'cpu', now: '0.02 vCPU' })
  expect(pulses(series('requests', [0, 0]), series('cpu', [null, null])).size).toBe(0)
})

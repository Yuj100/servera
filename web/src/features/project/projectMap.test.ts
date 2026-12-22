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

import { expect, it } from 'vitest'
import { requestRate } from './requestRate'

const at = (min: number) => new Date(min * 60_000).toISOString()

it('counts by the minute and leaves out the step that is still counted', () => {
  expect(requestRate([{ ts: at(0), requests: 60 }, { ts: at(5), requests: 2 }, { ts: at(10), requests: 1 }])).toEqual([
    { ts: at(0), value: 12 },
    { ts: at(5), value: 0.4 },
  ])
})

it('says nothing before there is a whole step', () => {
  expect(requestRate([])).toEqual([])
  expect(requestRate([{ ts: at(0), requests: 60 }])).toEqual([])
})

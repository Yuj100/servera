import { beforeEach, expect, it, vi } from 'vitest'
import { beginTrip, endTrip, forgetTrip, tripFrom, tripProblem } from './trip'

beforeEach(() => {
  const kept = new Map<string, string>()
  vi.stubGlobal('sessionStorage', { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => kept.set(k, v), removeItem: (k: string) => kept.delete(k) })
})

it('leads back into the project it began in, once', () => {
  beginTrip({ projectId: 'shop', dialog: true })
  expect(tripFrom('shop', 'dialog')).toBeUndefined()
  expect(endTrip('installed')).toBe('shop')
  expect(tripFrom('shop', 'dialog')).toBe('installed')
  expect(tripFrom('shop', 'map')).toBeUndefined()
  expect(tripFrom('blog', 'dialog')).toBeUndefined()
  forgetTrip()
  expect(tripFrom('shop', 'dialog')).toBeUndefined()
})

it('goes on at home when it began there', () => {
  beginTrip({})
  expect(endTrip('error')).toBeUndefined()
  expect(tripFrom('shop', 'map')).toBeUndefined()
})

it('says only what went wrong', () => {
  expect(tripProblem('installed')).toBeUndefined()
  expect(tripProblem('error')).toMatch(/Try again/)
  expect(tripProblem('invalid-state')).toMatch(/expired/)
})

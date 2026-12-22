import { describe, expect, it } from 'vitest'
import type { ProjectListItem } from '@/lib/types'
import { whatStops } from './stops'

const project = (kinds: string[], environments: Array<[id: string, services: number]> = []) =>
  [{ id: 'p', services: kinds.length, preview: kinds.length ? kinds.map((kind) => ({ kind })) : null, environments: environments.map(([id, services]) => ({ id, services })) }] as unknown as ProjectListItem[]

describe('what a delete stops', () => {
  const all = 'Running databases are backed up once more, then everything in it stops. '
  it('names the backup only where there is a database', () => {
    expect(whatStops(project(['app', 'database']), 'p')).toBe(all)
    expect(whatStops(project(['app']), 'p')).toBe('Everything in it stops. ')
  })
  it('says nothing of what is empty', () => {
    expect(whatStops(project([]), 'p')).toBe('')
    expect(whatStops(project(['database'], [['production', 1], ['staging', 0]]), 'p', 'staging')).toBe('')
    expect(whatStops(project(['database'], [['production', 1]]), 'p', 'production')).toBe(all)
  })
  it('expects databases while that is not known', () => {
    expect(whatStops(undefined, 'p')).toBe(all)
    expect(whatStops(project([], []), 'other')).toBe(all)
  })
})

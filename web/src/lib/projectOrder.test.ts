import { describe, expect, it } from 'vitest'
import { byUse, heldOrder } from './projectOrder'
import type { ProjectListItem } from './types'

const project = (id: string, day: number, favorite = false) => ({ id, favorite, updatedAt: `2026-01-0${day}T10:00:00Z`, preview: [] }) as unknown as ProjectListItem
const ids = (ps: ProjectListItem[]) => ps.map((p) => p.id).join(' ')

describe('the order of projects', () => {
  it('has the favorites first, then what was worked on last', () => {
    expect(ids([project('a', 1), project('b', 3), project('c', 2), project('d', 1, true)].sort(byUse))).toBe('d b c a')
    const deployed = { ...project('a', 1), preview: [{ at: '2026-01-09T10:00:00Z' }] } as unknown as ProjectListItem
    expect(ids([project('b', 3), deployed].sort(byUse))).toBe('a b')
  })

  it('stays while somebody looks, whatever is deployed', () => {
    expect(ids(heldOrder([project('a', 9), project('b', 3), project('c', 2)], ['b', 'c', 'a'], false))).toBe('b c a')
  })

  it('puts what was not there first or last, and moves a star at once', () => {
    const all = [project('a', 9), project('b', 3), project('new', 5)]
    expect(ids(heldOrder(all, ['b', 'a'], true))).toBe('new b a')
    expect(ids(heldOrder(all, ['b', 'a'], false))).toBe('b a new')
    expect(ids(heldOrder([project('a', 9, true), project('b', 3)], ['b', 'a'], false))).toBe('a b')
  })
})

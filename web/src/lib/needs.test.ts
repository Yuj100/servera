import { expect, test } from 'vitest'
import { needGroups, stateWord } from './needs'
import type { Need, NeedsList } from './types'

const row = (id: string, rank: Need['rank'], projectId?: string) => ({ id, rank, projectId, title: id }) as Need
const list = (state: NeedsList['state'], rows: Need[] = []) =>
  ({ state, rows, count: rows.filter((r) => r.rank !== 'idea').length, facts: [], checkedAt: null }) as NeedsList

test('says how things are, and never more than was read', () => {
  expect(stateWord(list('fine'), false)).toMatchObject({ label: 'All fine', tone: 'success' })
  expect(stateWord(list('fine', [row('a', 'idea')]), false).label).toBe('All fine')
  expect(stateWord(list('needs', [row('a', 'broken')]), false)).toMatchObject({ label: '1 needs you', tone: 'danger' })
  expect(stateWord(list('needs', [row('a', 'waiting'), row('b', 'waiting')]), false)).toMatchObject({ label: '2 need you', tone: 'warning' })
  expect(stateWord(list('unknown'), false).label).toBe('Cannot check')
  expect(stateWord(list('fine'), true)).toMatchObject({ label: 'Cannot check', tone: 'neutral' })
  expect(stateWord(undefined, false).label).toBe('Cannot check')
})

test('puts what is broken first, and a project’s own rows before the others', () => {
  const groups = needGroups([row('idea', 'idea'), row('far', 'broken', 'p2'), row('near', 'broken', 'p1'), row('wait', 'waiting')], 'p1')
  expect(groups.map((g) => [g.label, g.rows.map((r) => r.id)])).toEqual([
    ['Broken now', ['near', 'far']],
    ['Waiting for you', ['wait']],
    ['Worth doing', ['idea']],
  ])
})

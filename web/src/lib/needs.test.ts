import { expect, test } from 'vitest'
import { needWhere, proof, quietLine, stateWord, suggestion, troubles } from './needs'
import type { Need, NeedFact, NeedsList } from './types'

const row = (id: string, rank: Need['rank'], projectId?: string) => ({ id, rank, projectId, title: id }) as Need
const list = (state: NeedsList['state'], rows: Need[] = [], facts: NeedFact[] = []) =>
  ({ state, rows, count: rows.filter((r) => r.rank !== 'idea').length, facts, checkedAt: null }) as NeedsList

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
  const all = list('needs', [row('idea', 'idea'), row('wait', 'waiting'), row('far', 'broken', 'p2'), row('near', 'broken', 'p1')])
  expect(troubles(all, 'p1').map((r) => r.id)).toEqual(['near', 'far', 'wait'])
  expect(troubles(all).map((r) => r.id)).toEqual(['far', 'near', 'wait'])
})

test('suggests one thing, and only while nothing needs anyone', () => {
  const ideas = [row('first', 'idea'), row('second', 'idea')]
  expect(suggestion(list('fine', ideas))?.id).toBe('first')
  expect(suggestion(list('needs', [row('down', 'broken'), ...ideas]))).toBeUndefined()
  expect(suggestion(list('unknown', ideas))).toBeUndefined()
})

test('speaks of traffic only when it cannot be told', () => {
  const fact = (id: NeedFact['id'], fresh: boolean): NeedFact => ({ id, fresh, text: id, at: '' })
  expect(proof(list('fine', [], [fact('services', true), fact('requests', true), fact('disks', true)])).map((f) => f.id)).toEqual(['services', 'disks'])
  expect(proof(list('unknown', [], [fact('requests', false)])).map((f) => f.id)).toEqual(['requests'])
})

test('says why and where on one line', () => {
  const down = { ...row('a', 'broken', 'p1'), detail: 'It ran out of memory.', where: 'Storefront · staging' }
  expect(quietLine(down)).toBe('It ran out of memory · Storefront · staging')
  expect(quietLine(down, 'p1')).toBe('It ran out of memory · staging')
  expect(quietLine({ ...down, where: 'Storefront' }, 'p1')).toBe('It ran out of memory')
  expect(quietLine({ ...down, detail: undefined }, 'p2')).toBe('Storefront · staging')
  expect(needWhere(down, 'p2')).toBe('Storefront · staging')
  expect(needWhere({ ...down, where: 'Storefront' }, 'p1')).toBeUndefined()
})

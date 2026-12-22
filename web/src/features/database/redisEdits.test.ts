import { expect, test } from 'vitest'
import type { RedisKeyDetail, RedisValue } from '@/lib/types'
import { addRows, NONE, setCell, setNew, setRemoved } from './edits'
import { collectionId, partKey, toKeyWrite, withEdits } from './redisEdits'
import { keyTable } from './redisKeys'

const text = (t: string): RedisValue => ({ kind: 'text', text: t, bytes: t.length })
const of = (type: string, more: Partial<RedisKeyDetail>): RedisKeyDetail => ({ type, ttl: -1, size: 2, memory: 64, partial: false, ...more })
const hash = of('hash', { fields: [[text('name'), text('Ada')], [text('plan'), text('free')], [text('photo'), { kind: 'binary', bytes: 9 }]] })

test('shows what a hash holds with the changes that wait', () => {
  let t = setCell(NONE, { field: 'plan' }, 'value', 'pro', 'free')
  t = setRemoved(t, { field: 'name' }, true)
  t = setNew(addRows(t, {}), 1, 'field', 'city')
  const rows = withEdits(hash, t)
  expect(rows.map((r) => [r.state, ...r.cells])).toEqual([
    ['new', 'city', undefined],
    ['removed', 'name', 'Ada'],
    [undefined, 'plan', 'pro'],
    [undefined, 'photo', undefined],
  ])
  expect(rows[0].blank).toEqual(['required', 'empty'])
  expect([...rows[2].changed!]).toEqual([1])
  expect(rows[3].blank).toEqual(['', 'Binary · 9 B'])
})

test('writes each kind of collection the way the server takes it', () => {
  const plan = setNew(addRows(setCell(NONE, { field: 'plan' }, 'value', 'pro', 'free'), {}), 1, 'field', 'city')
  expect(toKeyWrite(collectionId('hash', '7531'), plan)).toEqual({
    op: 'edit',
    key: '7531',
    type: 'hash',
    changes: [
      { op: 'set', name: 'plan', value: 'pro' },
      { op: 'add', name: 'city', value: '' },
    ],
  })
  // An item is known by where it stands and what stood there; a new one has no place yet.
  const item = { index: '1', value: 'b' }
  const list = addRows(setRemoved(setCell(NONE, { index: '0', value: 'a' }, 'value', 'A', 'a'), item, true), { value: 'c' })
  expect(toKeyWrite(collectionId('list', '6c'), list).changes).toEqual([
    { op: 'set', name: '0', was: 'a', value: 'A' },
    { op: 'remove', name: '1', was: 'b' },
    { op: 'add', value: 'c' },
  ])
  expect(toKeyWrite(collectionId('set', '73'), addRows(setCell(NONE, { member: 'x' }, 'member', 'z', 'x'), { member: 'w' })).changes).toEqual([
    { op: 'set', name: 'x', value: 'z' },
    { op: 'add', name: 'w', value: 'w' },
  ])
  expect(toKeyWrite(collectionId('zset', '7a'), addRows(setCell(NONE, { member: 'ada' }, 'score', '9.5', '1'), { member: 'new', score: '3' })).changes).toEqual([
    { op: 'set', name: 'ada', value: '9.5' },
    { op: 'add', name: 'new', value: '3' },
  ])
})

test('a new part needs a name, an item none', () => {
  expect(() => toKeyWrite(collectionId('hash', '75'), addRows(NONE, { value: 'x' }))).toThrow('A new field needs a name.')
  expect(() => toKeyWrite(collectionId('zset', '7a'), addRows(NONE, { score: '1' }))).toThrow('A new member needs a name.')
  expect(() => toKeyWrite(collectionId('zset', '7a'), addRows(NONE, { member: 'ada' }))).toThrow('A new member needs a score.')
  expect(toKeyWrite(collectionId('list', '6c'), addRows(NONE, {})).changes).toEqual([{ op: 'add', value: '' }])
})

test('what is named by bytes has no name to change it by', () => {
  const { columns, rows } = keyTable(of('set', { items: [text('x'), { kind: 'binary', bytes: 4 }] }))
  expect(rows.map((r) => partKey('set', columns, r.cells))).toEqual([{ member: 'x' }, undefined])
  expect(partKey('stream', columns, rows[0].cells)).toBeUndefined()
})

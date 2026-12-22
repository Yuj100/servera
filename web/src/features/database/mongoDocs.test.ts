import { expect, test } from 'vitest'
import { bsonType, condition, documentTable, plainValue, readFilter, readOrder, readSort, withCondition, writeSort } from './mongoDocs'

test('makes a table of documents: a column for each field, with its type', () => {
  const t = documentTable([
    { _id: { $oid: '65a1f0c2e4b0a1b2c3d4e5f6' }, title: 'One', views: 3, tags: ['a', 'b'], at: { $date: '2026-12-01T10:00:00Z' } },
    { _id: 'two', title: null, views: 2.5, author: { name: 'Ada' } },
    { _id: 3, $serveraTooLarge: 300_000 },
  ])
  expect(t.columns.map((c) => `${c.name} ${c.type}${c.end ? ' end' : ''}`)).toEqual(['_id mixed', 'title string', 'views double end', 'tags array', 'at date', 'author object'])
  expect(t.rows[0].cells).toEqual(['65a1f0c2e4b0a1b2c3d4e5f6', 'One', '3', '["a", "b"]', '2026-12-01T10:00:00Z', undefined])
  expect(t.rows[1].cells.slice(1)).toEqual([undefined, '2.5', undefined, undefined, '{ name: "Ada" }'])
  expect(t.rows[1].blank?.slice(1, 4)).toEqual(['null', '', ''])
  expect(t.rows[2].blank?.[1]).toBe('293 KB')
})

test('names a value’s type, and writes it the way it is pasted', () => {
  expect([1, 1.5, true, null, 'x', [], {}, { $numberLong: '5' }].map(bsonType)).toEqual(['int', 'double', 'bool', 'null', 'string', 'array', 'object', 'long'])
  expect(plainValue({ $numberLong: '12345678901234567' })).toBe('12345678901234567')
  expect(plainValue({ $binary: { base64: 'AA==', subType: '00' } })).toBe('BinData(0, "AA==")')
})

test('takes a filter without its braces, and an ObjectId alone', () => {
  expect(readFilter(' status: "paid" ')).toBe('{ status: "paid" }')
  expect(readFilter('{ a: 1 }')).toBe('{ a: 1 }')
  expect(readFilter('65a1f0c2e4b0a1b2c3d4e5f6')).toBe('{ _id: ObjectId("65a1f0c2e4b0a1b2c3d4e5f6") }')
  expect(readFilter('{ }')).toBe('')
})

test('writes a condition in the type of its field', () => {
  expect(condition({ c: 'views', op: 'gt', v: '5' }, 'int')).toBe('{ $gt: 5 }')
  expect(condition({ c: 'views', op: 'eq', v: '12345678901234567890' }, 'long')).toBe('NumberLong("12345678901234567890")')
  expect(condition({ c: 'code', op: 'eq', v: '5' }, 'string')).toBe('"5"')
  expect(condition({ c: 'at', op: 'lt', v: '2026-12-01' }, 'date')).toBe('{ $lt: ISODate("2026-12-01T00:00:00.000Z") }')
  expect(condition({ c: 'path', op: 'contains', v: 'a/b.c' }, 'string')).toBe('/a\\/b\\.c/i')
  expect(condition({ c: '_id', op: 'neq', v: '65a1f0c2e4b0a1b2c3d4e5f6' }, 'objectId')).toBe('{ $ne: ObjectId("65a1f0c2e4b0a1b2c3d4e5f6") }')
})

test('adds a condition to what was written, one for each field', () => {
  expect(withCondition('', 'status', '"paid"')).toBe('{ status: "paid" }')
  expect(withCondition('{ status: "a, b}", at: { $gt: 1 } }', 'status', '"open"')).toBe('{ status: "open", at: { $gt: 1 } }')
  expect(withCondition('{ at: { $gt: 1 } }', 'at', '{ $lt: 9 }')).toBe('{ at: { $gt: 1, $lt: 9 } }')
  expect(withCondition('{ at: { $gt: 1, $lt: 9 } }', 'at', '{ $gt: 3 }')).toBe('{ at: { $lt: 9, $gt: 3 } }')
  expect(withCondition('{ name: /^a, b/i }', 'a.b', 'null')).toBe('{ name: /^a, b/i, "a.b": null }')
  expect(withCondition('{ ...x }', 'a', '1')).toBe('{ $and: [{ ...x }, { a: 1 }] }')
})

test('reads the order of one field', () => {
  expect(readSort('{ created: -1 }')).toEqual({ column: 'created', desc: true })
  expect(readSort('{ "a.b": 1 }')).toEqual({ column: 'a.b', desc: false })
  expect(readSort('{ a: 1, b: 1 }')).toBeUndefined()
  expect(writeSort({ column: 'a.b', desc: true })).toBe('{ "a.b": -1 }')
})

test('takes an order as a name, a pair or an expression', () => {
  expect(readOrder('-created')).toBe('{ created: -1 }')
  expect(readOrder('author.name')).toBe('{ "author.name": 1 }')
  expect(readOrder('a: 1, b: -1')).toBe('{ a: 1, b: -1 }')
  expect(readOrder('{}')).toBe('')
})

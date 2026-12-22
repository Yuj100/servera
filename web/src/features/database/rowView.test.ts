import { expect, test } from 'vitest'
import type { DBColumn, DBRowsPage } from '@/lib/types'
import { NONE, setCell, setRemoved } from './edits'
import { cutOf, duplicate, keyOf, newRowView, rowsToShow, rowView, toJSON, toCSV, toSheet } from './rowView'

const column = (name: string, more: Partial<DBColumn> = {}): DBColumn => ({ name, type: 'text', nullable: true, default: null, pk: false, generated: false, ...more })
const columns = [column('id', { type: 'bigint', pk: true, nullable: false, default: "nextval('orders_id_seq')" }), column('status', { nullable: false }), column('note')]

test('scrolls over as many rows as there are, or as many as were seen', () => {
  expect(rowsToShow({ total: 14_310, exact: true, filtered: false, reached: 100 })).toEqual({ rows: 14_310, sure: true })
  expect(rowsToShow({ total: 9_000_000, exact: false, filtered: false, reached: 100 })).toEqual({ rows: 9_000_000, sure: false })
  // The estimate is of the whole table: with a filter it says nothing.
  expect(rowsToShow({ total: 9_000_000, exact: false, filtered: true, reached: 300 })).toEqual({ rows: 400, sure: false })
  expect(rowsToShow({ total: -1, exact: false, filtered: false, reached: 100 })).toEqual({ rows: 200, sure: false })
  expect(rowsToShow({ total: 9_000_000, exact: false, filtered: true, reached: 300, end: 342 })).toEqual({ rows: 342, sure: true })
  // The table grew past its last estimate.
  expect(rowsToShow({ total: 150, exact: false, filtered: false, reached: 200 })).toEqual({ rows: 300, sure: false })
})

test("finds a row's key and its shortened cells", () => {
  expect(keyOf(columns, ['7', 'open', null])).toEqual({ id: '7' })
  expect(keyOf([column('a')], ['x'])).toBeUndefined()
  const page = { cut: [[2, 1], [2, 2], [5, 0]] } as unknown as DBRowsPage
  expect(cutOf(page, 2)).toEqual(new Set([1, 2]))
  expect(cutOf(page, 3)).toBeUndefined()
})

test('lays held changes over a row and stays the same object until one changes', () => {
  const cells = ['7', 'open', 'a long te']
  const plain = rowView('7', columns, cells, new Set([2]), undefined)
  expect(rowView('7', columns, cells, new Set([2]), undefined)).toBe(plain)
  const edits = setCell(NONE, { id: '7' }, 'note', 'short', 'a long te')
  const edited = rowView('7', columns, cells, new Set([2]), Object.values(edits.rows)[0])
  expect(edited.cells).toEqual(['7', 'open', 'short'])
  expect(edited.changed).toEqual(new Set([2]))
  expect(edited.cut).toEqual(new Set())
  const gone = setRemoved(edits, { id: '7' }, true)
  expect(rowView('7', columns, cells, undefined, Object.values(gone.rows)[0]).state).toBe('removed')
})

test('says what the database fills in to a new row', () => {
  expect(newRowView(columns, { id: 1, values: { note: 'x' } })).toMatchObject({ cells: [undefined, undefined, 'x'], blank: ['default', 'required', 'NULL'], state: 'new' })
  expect(duplicate(columns, ['7', 'open', null])).toEqual({ status: 'open', note: null })
  // A key the database does not make is copied, to be changed.
  expect(duplicate([column('code', { pk: true }), column('sum', { generated: true })], ['A', '3'])).toEqual({ code: 'A' })
})

test('copies rows for a sheet and as JSON', () => {
  expect(toCSV(['id', 'a "b"'], [['1', 'x, y'], ['2', null], ['3', '']])).toBe('id,"a ""b"""\r\n1,"x, y"\r\n2,\r\n3,""\r\n')
  expect(toSheet(['id', 'note'], [['1', 'a\tb'], ['2', null], ['3', 'say "hi"']])).toBe('id\tnote\n1\t"a\tb"\n2\t\n3\t"say ""hi"""')
  const kinds = [
    { name: 'id', kind: 'number' },
    { name: 'big', kind: 'number' },
    { name: 'on', kind: 'boolean' },
    { name: 'data', kind: 'json' },
    { name: 'code', kind: 'text' },
    { name: 'none', kind: 'text' },
  ]
  expect(toJSON(kinds, ['7', '12345678901234567890', 'true', '{"a": 1.0}', '0042', undefined])).toBe(
    '{\n  "id": 7,\n  "big": 12345678901234567890,\n  "on": true,\n  "data": {\n    "a": 1.0\n  },\n  "code": "0042"\n}',
  )
})

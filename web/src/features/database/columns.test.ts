import { expect, test } from 'vitest'
import { fitWidths, kindOf, kindOfValues, naturalWidth, shortType, typeChoices } from './columns'

test('reads what a column holds from its type', () => {
  const kinds = {
    bigint: 'number',
    'numeric(10,2)': 'number',
    'double precision': 'number',
    'int unsigned': 'number',
    'tinyint(1)': 'number',
    'integer[]': 'other',
    interval: 'other',
    boolean: 'boolean',
    'timestamp with time zone': 'time',
    'datetime(6)': 'time',
    date: 'time',
    jsonb: 'json',
    bytea: 'binary',
    longblob: 'binary',
    'varbinary(16)': 'binary',
    "enum('a','b')": 'choice',
    'character varying(80)': 'text',
    'varchar(255)': 'text',
    text: 'text',
    uuid: 'other',
    order_status: 'other',
  }
  for (const [type, kind] of Object.entries(kinds)) expect(kindOf(type), type).toBe(kind)
  expect(kindOf(undefined)).toBe('other')
})

test('writes types in as many letters as they need', () => {
  const types = {
    'timestamp with time zone': 'timestamptz',
    'timestamp(3) without time zone': 'timestamp',
    'character varying(80)': 'varchar(80)',
    'character(2)': 'char(2)',
    'character varying(20)[]': 'varchar(20)[]',
    'double precision': 'double',
    'public.order_status': 'order_status',
    'billing."Kind"': 'Kind',
    '"Kind"[]': 'Kind[]',
    "enum('open','it''s')": 'enum',
    'numeric(10,2)': 'numeric(10,2)',
    'vector(3)': 'vector(3)',
    'bigint unsigned': 'bigint unsigned',
  }
  for (const [type, short] of Object.entries(types)) expect(shortType(type), type).toBe(short)
})

test("finds the choices in MySQL's own type", () => {
  expect(typeChoices("enum('open','it''s, paid','')")).toEqual(['open', "it's, paid", ''])
  expect(typeChoices('varchar(20)')).toBeUndefined()
})

test('knows what a result holds by its values', () => {
  expect(kindOfValues(['1', null, '-2.50', '1e6', '.5'])).toBe('number')
  expect(kindOfValues(['0', '0.5'])).toBe('number')
  expect(kindOfValues(['1', 'x'])).toBe('other')
  expect(kindOfValues(['0042', '0043'])).toBe('other')
  expect(kindOfValues([null, null])).toBe('other')
  expect(kindOfValues(['2026-12-19'])).toBe('other')
  expect(kindOfValues(['\\xff00', null, '\\x'])).toBe('binary')
  expect(kindOfValues(['0xFFD8'])).toBe('binary')
})

test('gives the room that is left to the columns that were cut', () => {
  expect(fitWidths([80, 200], 1000)).toEqual([80, 200])
  expect(fitWidths([80, 900], 1000)).toEqual([80, 900])
  expect(fitWidths([80, 2000], 1000)).toEqual([80, 920])
  expect(fitWidths([2000, 400, 2000], 1200)).toEqual([400, 400, 400])
  expect(fitWidths([80, 2000], 300)).toEqual([80, 320]) // it scrolls sideways instead
  expect(naturalWidth('id', 'bigint', ['1', '2'])).toBeLessThan(naturalWidth('id', 'bigint', ['1'.repeat(40)]))
})

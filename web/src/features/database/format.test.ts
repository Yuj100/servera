import { expect, test } from 'vitest'
import { compactJSON, parseJSON, prettyJSON, rewriteJSON, sentence, statusWords } from './format'

const LONG = '{"id":12345678901234567890,"price":1.0,"name":"a: {b}, \\"c\\"","tags":[],"in":{"x":[1,2]}}'

test('lays JSON out without touching a value', () => {
  expect(prettyJSON(LONG)).toBe(`{
  "id": 12345678901234567890,
  "price": 1.0,
  "name": "a: {b}, \\"c\\"",
  "tags": [],
  "in": {
    "x": [
      1,
      2
    ]
  }
}`)
  expect(compactJSON(prettyJSON(LONG)!)).toBe(LONG)
  expect(prettyJSON('hello')).toBeNull()
  expect(prettyJSON('{not json}')).toBeNull()
  expect(prettyJSON('5')).toBeNull()
})

test('keeps numbers longer than JavaScript holds', () => {
  expect(parseJSON(LONG)).toMatchObject({ id: 12345678901234567890n, price: 1 })
  expect(parseJSON('12')).toBeUndefined()
})

test('writes a value back the way it was', () => {
  expect(rewriteJSON('{"a":1}', '{\n  "a": 2\n}')).toBe('{"a":2}')
  expect(rewriteJSON('{\n "a": 1\n}', '{\n  "a": 2\n}')).toBe('{\n  "a": 2\n}')
  expect(rewriteJSON('{"a":1}', '{oops')).toBe('{oops')
})

test('begins a sentence with a capital, and a name as it is written', () => {
  expect(['permission denied for table orders', "can't reach it", 'node2 is offline', 'fsn1-a is offline', 'pg_trgm is missing', 'Fine'].map(sentence)).toEqual([
    'Permission denied for table orders',
    "Can't reach it",
    'node2 is offline',
    'fsn1-a is offline',
    'pg_trgm is missing',
    'Fine',
  ])
})

test('says what a statement did', () => {
  expect(['INSERT 0 3', 'UPDATE 1', 'DELETE 0', '2 rows affected', 'CREATE TABLE', 'DROP MATERIALIZED VIEW', 'VACUUM', 'OK', undefined].map((s) => statusWords(s))).toEqual([
    '3 rows added',
    '1 row changed',
    '0 rows deleted',
    '2 rows changed',
    'Table created',
    'Materialized view dropped',
    'Done',
    'Done',
    'Done',
  ])
})

test('says what a MySQL statement did, which answers with rows whatever it was', () => {
  const did = (asked: string, status = '0 rows affected') => statusWords(status, asked)
  expect(did('update notes set done = 1', '4,096 rows affected')).toBe('4,096 rows changed')
  expect(did('create table notes (id int)')).toBe('Table created')
  expect(did('CREATE UNIQUE INDEX n ON notes (id)')).toBe('Index created')
  expect(did('drop view open_notes')).toBe('View dropped')
  expect(did('delete from notes where false')).toBe('0 rows changed')
})

import { expect, test } from 'vitest'
import type { RedisKey, RedisKeyDetail, RedisValue } from '@/lib/types'
import { addressHex, goesAt, inOrder, keyAddress, keyFacts, keyPattern, keyTable, replyTable, textHex, timeLeft } from './redisKeys'

const text = (t: string): RedisValue => ({ kind: 'text', text: t, bytes: t.length })
const key = (t: string): RedisKey => ({ hex: textHex(t), key: text(t), preview: text(''), size: 1, ttl: -1, type: 'string' })

test('names a key in the address by its text, or by its bytes', () => {
  expect(keyAddress(key('user:1'))).toBe('user:1')
  expect(addressHex('user:1')).toBe('757365723a31')
  const bytes = { hex: 'ff00', key: { kind: 'binary', bytes: 2 } as RedisValue }
  expect(addressHex(keyAddress(bytes))).toBe('ff00')
  // A key whose text reads like bytes is not taken for them.
  expect(addressHex(keyAddress(key('0xff')))).toBe(textHex('0xff'))
})

test('looks for a part of a name anywhere, and takes a pattern as it is', () => {
  expect(keyPattern(' ')).toBe('*')
  expect(keyPattern('user')).toBe('*user*')
  expect(keyPattern('user:*')).toBe('user:*')
})

test('orders names the way they are counted, and ids by their letters', () => {
  const ordered = (...names: string[]) => inOrder(names.map(key)).map((k) => k.key.text)
  expect(ordered('user:10', 'cart', 'user:2')).toEqual(['cart', 'user:2', 'user:10'])
  expect(ordered('s:0cdf', 's:00c096', 's:0c6ad4', 's:0c12')).toEqual(['s:00c096', 's:0c12', 's:0c6ad4', 's:0cdf'])
})

test('says how long is left in the largest unit', () => {
  expect(timeLeft(-1)).toBeUndefined()
  expect(timeLeft(8_100_000)).toBe('2 hr')
  expect(timeLeft(2_400_000)).toBe('40 min')
  expect(timeLeft(300)).toBe('0 s')
  // A moment after it was set to a day, two hours, one minute.
  expect([86_399_800, 7_199_700, 59_900].map(timeLeft)).toEqual(['1 day', '2 hr', '1 min'])
})

test('says when a key goes, if ever', () => {
  expect(goesAt(-1, 0)).toBeUndefined()
  expect(goesAt(Number.MAX_SAFE_INTEGER, 0)).toBeUndefined()
  expect(goesAt(60_000, 0)).toBe('1970-01-01T00:01:00.000Z')
})

test('says what a key is in one line, and what of it is shown', () => {
  const list = { type: 'list', size: 12_400, memory: 2048, ttl: 7_200_000, partial: true, items: [text('a'), text('b')] } as RedisKeyDetail
  expect(keyFacts(list)).toBe('list · 12,400 items · 2 KB · first 2 shown · expires in 2 hr')
  expect(keyFacts({ type: 'string', size: 5, memory: 60, ttl: -1, partial: false, value: text('hello') })).toBe('string · 5 B')
})

test('makes a table of a stream: one column for each field', () => {
  const t = keyTable({
    type: 'stream', size: 2, memory: 1, ttl: -1, partial: false,
    entries: [
      { id: '2-0', fields: [[text('path'), text('/')], [text('ms'), text('12')]] },
      { id: '1-0', fields: [[text('path'), { kind: 'image', mime: 'image/png', bytes: 2048 }]] },
    ],
  })
  expect(t.columns.map((c) => c.name)).toEqual(['id', 'path', 'ms'])
  expect(t.rows[1].cells).toEqual(['1-0', undefined, undefined])
  expect(t.rows[1].blank).toEqual(['', 'PNG image · 2 KB', ''])
})

test('reads a flat reply as rows and leaves a deeper one alone', () => {
  expect(replyTable({ name: 'Ada', logins: 3 })).toMatchObject({ columns: ['field', 'value'], rows: [['name', 'Ada'], ['logins', '3']] })
  expect(replyTable(['a', null])).toMatchObject({ columns: ['index', 'value'], rows: [['0', 'a'], ['1', null]] })
  for (const other of [['0', ['a', 'b']], [], {}, null, 'OK', 12]) expect(replyTable(other)).toBeUndefined()
})

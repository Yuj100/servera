import { expect, test } from 'vitest'
import { shellText } from './shell'
import { readDocument } from './shellRead'

const read = (s: string) => {
  const r = readDocument(s)
  if ('problem' in r) throw new Error(r.problem.text)
  return JSON.parse(r.json) as unknown
}
const wrong = (s: string) => {
  const r = readDocument(s)
  return 'problem' in r ? [r.problem.text, s.slice(r.problem.at!.from, r.problem.at!.to)] : undefined
}

test('reads back every value it writes', () => {
  const doc = {
    _id: { $oid: '65a1f0c2e4b0a1b2c3d4e5f6' },
    title: 'He said "a\\b"\n',
    'odd name': [1, -2.5, true, null, [], {}],
    at: { $date: '2026-12-01T10:00:00.000Z' },
    before: { $date: { $numberLong: '-62135596800000' } },
    big: { $numberLong: '12345678901234567' },
    price: { $numberDecimal: '9.90' },
    key: { $uuid: '3b241101-e2bb-4255-8caf-4136c566a962' },
    file: { $binary: { base64: 'AAEC', subType: '05' } },
    match: { $regularExpression: { pattern: '^a', options: 'i' } },
    clock: { $timestamp: { t: 5, i: 1 } },
    low: { $minKey: 1 },
    deep: { list: [{ a: 1 }, { b: { c: 'x' } }] },
  }
  expect(read(shellText(doc))).toEqual(doc)
})

test('takes JSON, Extended JSON and what people type', () => {
  expect(read('{"a": 1, "at": {"$date": "2026-12-01T10:00:00Z"}}')).toEqual({ a: 1, at: { $date: '2026-12-01T10:00:00Z' } })
  expect(read("{ a: 'it\\'s', b: [1, 2,], // two\n c: new Date('2026-12-01') }")).toEqual({ a: "it's", b: [1, 2], c: { $date: '2026-12-01T00:00:00.000Z' } })
  expect(read('{ n: Long("5"), i: NumberInt(3), big: 12345678901234567890 }')).toEqual({ n: { $numberLong: '5' }, i: 3, big: { $numberLong: '12345678901234567890' } })
  expect(readDocument('{ price: 1.0, x: .5, e: 1e3 }')).toEqual({ json: '{"price":1.0,"x":0.5,"e":1e3}' })
})

test('says what is wrong, where', () => {
  expect(wrong('{ a: 1 b: 2 }')).toEqual(['A comma is missing before this', 'b'])
  expect(wrong('{ a: }')).toEqual(['A value is missing here', '}'])
  expect(wrong('{ a: open }')).toEqual(['A text stands in quotes: "open"', 'open'])
  expect(wrong('{ a: "x }')).toEqual(['The quote is not closed', '"x }'])
  expect(wrong('{ a: [1, 2 }')).toEqual(['A comma is missing before this', '}'])
  expect(wrong('{ a: 1')).toEqual(['{ is not closed', '{'])
  expect(wrong('{ a: 1 } }')).toEqual(['There is more after the end of the document', '}'])
  expect(wrong('{ id: ObjectId("12") }')).toEqual(['ObjectId does not take this', 'ObjectId("12")'])
  expect(wrong('')).toEqual(['A document begins with {', ''])
  expect(wrong('{ a: process.exit() }')).toEqual(['A text stands in quotes: "process"', 'process'])
})

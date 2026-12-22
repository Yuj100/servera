import { describe, expect, it } from 'vitest'
import type { LogRecord } from '@/lib/types'
import { chunked, factsOf, FAILS, firstLines, GOES_ON, type Line, lineOf, markOf, messageAt, messageOf, pieces, SAME_PLACE, SAME_SERVICE, SAME_TIME, withoutStamp } from './line'

const record = (o: Partial<LogRecord>): LogRecord => ({
  id: 1,
  ts: '2026-12-22T01:02:03.500Z',
  serviceId: 's',
  service: 'api',
  deploymentId: null,
  replica: 'srv-api-0af3-0',
  stream: 'stdout',
  level: 'info',
  message: '',
  ...o,
})

describe('a line', () => {
  it('loses the time it repeats, in any zone, and keeps one that says something else', () => {
    const ts = '2026-12-22T01:02:03.500Z'
    expect(withoutStamp('2026-12-22 01:02:03.123 UTC [64] LOG:  checkpoint', ts)).toBe('[64] LOG:  checkpoint')
    expect(withoutStamp('[2026-12-22T01:02:03Z] started', ts)).toBe('started')
    expect(withoutStamp('2026/12/22 04:02:02 [notice] in Istanbul', ts)).toBe('[notice] in Istanbul')
    expect(withoutStamp('2026-12-20 01:02:03 replayed', ts)).toBe('2026-12-20 01:02:03 replayed')
    expect(withoutStamp('2026-12-22 01:07:41 due then', ts)).toBe('2026-12-22 01:07:41 due then')
    expect(withoutStamp('2026-12-22 01:02:03 ', ts)).toBe('2026-12-22 01:02:03 ')
  })

  it('shows its fields without what every line has', () => {
    const l = lineOf(record({ message: 'request completed', attributes: { time: Date.parse('2026-12-22T01:02:03.400Z'), pid: 1, hostname: 'x', v: 1, status: 200, route: '/v1/orders' } }))
    expect(l.fields).toEqual([['status', '200'], ['route', '/v1/orders']])
    expect(l.cells).toEqual({ service: 'api', replica: '#1' })
  })

  it('says what an error in a field says of itself', () => {
    const l = lineOf(record({ level: 'error', message: 'charge failed', attributes: { err: { type: 'TimeoutError', message: 'took too long', stack: 'TimeoutError: took too long\n    at charge' } } }))
    expect(l.fields).toEqual([['err', 'TimeoutError: took too long']])
    expect(l.error).toBe(true)
  })

  it('is its fields when it is JSON without a message', () => {
    const l = lineOf(record({ message: '{"id":"evt_1","live":true}', attributes: { id: 'evt_1', live: true } }))
    expect(l.text).toBe('')
    expect(l.fields).toEqual([['id', 'evt_1'], ['live', 'true']])
  })

  it('has no colour codes and no blank end', () => {
    expect(lineOf(record({ message: '\u001b[32mReady\u001b[39m in 1.2s\n\n' })).text).toBe('Ready in 1.2s')
  })

  it('begins at its first word, but keeps the place of what is set in', () => {
    expect(lineOf(record({ message: ' GET /cart 200 in 30ms' })).text).toBe('GET /cart 200 in 30ms')
    expect(lineOf(record({ message: '    at total (/app/cart.js:22:31)' })).text).toBe('    at total (/app/cart.js:22:31)')
  })
})

describe('what a line says, by name', () => {
  it('names a field inside another by its whole name, and says which can be searched for', () => {
    const facts = factsOf(record({ attributes: { status: 200, note: '', gone: null, tags: ['a', 'b'], err: { type: 'TimeoutError', at: { file: 'pay.js' } }, empty: {} } }))
    expect(facts).toEqual([
      { name: 'status', value: '200', asked: true },
      { name: 'note', value: '', asked: false },
      { name: 'gone', value: 'null', asked: false },
      { name: 'tags', value: '["a","b"]', asked: false },
      { name: 'err.type', value: 'TimeoutError', asked: false },
      { name: 'err.at.file', value: 'pay.js', asked: false },
      { name: 'empty', value: '{}', asked: false },
    ])
  })

  it('ends with what every line of the program has', () => {
    const facts = factsOf(record({ attributes: { time: Date.parse('2026-12-22T01:02:03.400Z'), pid: 1, status: 200 } }))
    expect(facts.map((f) => f.name)).toEqual(['status', 'time', 'pid'])
  })

  it('has none when it is plain text', () => {
    expect(factsOf(record({ message: 'ready' }))).toEqual([])
  })
})

/** A line, by when it was written: `n` seconds after noon. */
const line = (n: number, text = `line ${n}`, o: Partial<Line> = {}): Line => ({ key: String(n), ts: new Date(Date.UTC(2026, 2, 4, 12, 0, 0, n * 1000)).toISOString(), text, place: '', ...o })

describe('how a line stands to the one before', () => {
  const at = (place: string, service = place) => ({ place, cells: { service } })
  const head = line(1.1, 'Error: connect ECONNREFUSED', { error: true, ...at('worker') })
  const frame = line(1.2, '    at Worker.process (worker.js:88)', at('worker'))
  const flags = (...of: Parameters<typeof markOf>) => markOf(...of) & (GOES_ON | FAILS | SAME_TIME | SAME_SERVICE | SAME_PLACE)

  it('shares the red of what it goes on from, only at the same place and moment', () => {
    expect(flags(head, undefined, 0)).toBe(FAILS)
    expect(flags(frame, head, FAILS)).toBe(GOES_ON | FAILS | SAME_TIME | SAME_SERVICE | SAME_PLACE)
    expect(flags({ ...frame, ...at('api') }, head, FAILS)).toBe(SAME_TIME)
    expect(flags(line(4, frame.text, at('worker')), head, FAILS)).toBe(SAME_SERVICE | SAME_PLACE)
    expect(flags(line(1.2, 'retrying in 2 s', at('worker')), head, FAILS)).toBe(SAME_TIME | SAME_SERVICE | SAME_PLACE)
  })

  it('knows another replica of the same service', () => {
    expect(flags(line(1.2, 'ready', at('api-2', 'api')), line(1.1, 'ready', at('api-1', 'api')), 0)).toBe(SAME_TIME | SAME_SERVICE)
  })

  it('stands alone when nobody knows where it comes from', () => {
    expect(flags(line(1.2, frame.text, { place: undefined }), { ...head, place: undefined }, FAILS)).toBe(SAME_TIME)
  })

  it('has a time of its own in a new second, even a moment later', () => {
    expect(flags(line(2, 'later', at('worker')), line(1.99, 'before', at('worker')), 0)).toBe(SAME_SERVICE | SAME_PLACE)
  })

  it('says a second again when it goes on for long, but not inside a message', () => {
    const times = (texts: string[]) => chunked(texts.map((t, i) => line(1 + i / 100, t)), []).flatMap((c) => c.marks.flatMap((m, i) => (m & SAME_TIME ? [] : [i])))
    expect(times(Array<string>(20).fill('ready'))).toEqual([0, 8, 16])
    expect(times(['Error: no', ...Array<string>(10).fill('    at a (b.js:1)'), 'ready', 'ready'])).toEqual([0, 11])
  })
})

describe('a message of several lines', () => {
  const written = (text: string) => text.split('\n').map((t, i) => line(i / 100, t))
  const firsts = (text: string) => firstLines(written(text)).map((l) => l.text)

  it('holds a stack trace, whatever wrote it', () => {
    expect(firsts('Error: refused\n    at a (b.js:1:2)\n    at c (d.js:3:4) {\n  code: 1,\n}\nretrying')).toEqual(['Error: refused', 'retrying'])
    expect(firsts('java.io.IOException: gone\n\tat a.B.c(B.java:1)\nCaused by: x\n\t... 3 more\nready')).toEqual(['java.io.IOException: gone', 'ready'])
    expect(firsts('Traceback (most recent call last):\n  File "a.py", line 1, in <module>\n    a()\n    ~^^\nValueError: no\nready')).toEqual(['Traceback (most recent call last):', 'ready'])
    expect(firsts('Traceback (most recent call last):\n  File "a.py", line 1, in <module>\n    a()\nrequests.exceptions.ReadTimeout: no\nready')).toEqual(['Traceback (most recent call last):', 'ready'])
    expect(firsts('panic: nil map\n\ngoroutine 1 [running]:\nmain.(*S).do(0x1, {0x2, 0x3})\n\t/a/main.go:1 +0x1\nmain.main()\n\t/a/main.go:9 +0x2\ncreated by main.run in goroutine 1\n\t/a/main.go:4 +0x3\nready')).toEqual(['panic: nil map', 'ready'])
    expect(firsts('PHP Fatal error:  Uncaught Exception: x in /a.php:3\nStack trace:\n#0 /a.php(7): b()\n#1 {main}\n  thrown in /a.php on line 3\nready')).toEqual(['PHP Fatal error:  Uncaught Exception: x in /a.php:3', 'ready'])
  })

  it('leaves lines alone that only look like a part of one', () => {
    expect(firsts('listening\nmain.main()\nTimeoutError: took too long')).toHaveLength(3)
    expect(firsts('TimeoutError: one\n    at a (b.js:1:2)\nTimeoutError: two\n    at a (b.js:1:2)')).toEqual(['TimeoutError: one', 'TimeoutError: two'])
    expect(firsts('#12 is on its way\n#13 is on its way')).toHaveLength(2)
  })

  it('is found from any of its lines', () => {
    const lines = written('ready\nError: refused\n    at a (b.js:1:2)\n    at c (d.js:3:4)\nready')
    for (const at of [1, 2, 3]) expect(messageAt(lines, at)).toEqual([1, 2, 3])
    expect(messageAt(lines, 0)).toEqual([0])
    expect(messageAt(lines, 4)).toEqual([4])
    const records = lines.map((l, i) => record({ id: i, ts: l.ts, message: l.text }))
    expect(messageOf(records, 3).map((r) => r.id)).toEqual([1, 2, 3])
    expect(messageOf(records, 9)).toEqual([])
  })

  it('stays one when another service writes in between', () => {
    const at = (place: string) => ({ place, cells: { service: place } })
    const lines = [line(1, 'Error: refused', { error: true, ...at('worker') }), line(1.01, 'GET / 200', at('api')), line(1.02, '    at a (b.js:1:2)', at('worker')), line(1.03, '  "id": 1', at('api')), line(1.04, 'retrying', at('worker'))]
    for (const i of [0, 2]) expect(messageAt(lines, i)).toEqual([0, 2])
    expect(messageAt(lines, 1)).toEqual([1, 3])
    expect(firstLines(lines).map((l) => l.text)).toEqual(['Error: refused', 'GET / 200', 'retrying'])
    const marks = chunked(lines, []).flatMap((c) => c.marks)
    // It is as red as its first line, and says its service again: the line above is another one's.
    expect(marks.map((m) => !!(m & FAILS))).toEqual([true, false, true, false, false])
    expect(marks.some((m) => m & GOES_ON)).toBe(false)
  })
})

describe('chunks', () => {
  const lines = Array.from({ length: 300 }, (_, i) => line(i + 1000))
  const all = (cs: { lines: Line[] }[]) => cs.flatMap((c) => c.lines.map((l) => l.key))

  it('hold every line once and in order', () => {
    const cs = chunked(lines, [])
    expect(all(cs)).toEqual(lines.map((l) => l.key))
    expect(cs.map((c) => c.lines.length)).toEqual([64, 64, 64, 64, 44])
  })

  it('stay the same objects when lines arrive at the end', () => {
    const a = chunked(lines, [])
    const b = chunked([...lines, line(1300)], a)
    expect(b.slice(0, 4).every((c, i) => c === a[i])).toBe(true)
    expect(b[4].lines).toHaveLength(45)
    expect(chunked([...lines], a)[4]).toBe(a[4])
  })

  it('stay when older lines arrive at the start, or the oldest are let go', () => {
    const a = chunked(lines, [])
    const older = Array.from({ length: 100 }, (_, i) => line(i + 900))
    const b = chunked([...older, ...lines], a)
    expect(all(b)).toEqual([...older, ...lines].map((l) => l.key))
    // All but the first, whose first line now has one before it.
    expect(a.slice(1).every((c) => b.includes(c))).toBe(true)
    const c = chunked(lines.slice(70), a)
    expect(all(c)).toEqual(lines.slice(70).map((l) => l.key))
    expect(a.slice(2).every((x) => c.includes(x))).toBe(true)
  })

  it('stay when their lines are made anew with the same keys', () => {
    const a = chunked(lines, [])
    const b = chunked(lines.map((l) => ({ ...l })), a)
    expect(b.every((c, i) => c === a[i])).toBe(true)
  })

  it('end with their day', () => {
    const day = (d: number) => ({ ...line(d), ts: new Date(2026, 2, d, 12).toISOString() })
    expect(chunked([day(1), day(1), day(2), day(3)].map((l, i) => ({ ...l, key: String(i) })), []).map((c) => c.lines.length)).toEqual([2, 1, 1])
  })

  it('learn the head of a trace that arrives after its frames', () => {
    const frame = line(1.5, '    at a (b.js:1)')
    const a = chunked([frame, line(3)], [])
    expect(a[0].marks[0]).toBe(0)
    const b = chunked([line(1, 'Error: no', { error: true }), frame, line(3)], a)
    expect(b.flatMap((c) => c.marks).map((m) => m & (GOES_ON | FAILS))).toEqual([FAILS, GOES_ON | FAILS, 0])
  })

  it('learn it also when another service wrote in between', () => {
    const [head, other, frame] = [line(1, 'Error: no', { error: true }), line(1.2, 'ready', { place: 'api' }), line(1.5, '    at a (b.js:1)')]
    const a = chunked([other, frame], [])
    expect(a[0].marks[1] & FAILS).toBe(0)
    expect(chunked([head, other, frame], a).flatMap((c) => c.marks).map((m) => m & FAILS)).toEqual([FAILS, 0, FAILS])
  })

  it('give a line its time once the one it shared it with is gone', () => {
    const a = chunked([line(1.1), line(1.2)], [])
    expect(a[0].marks[1] & SAME_TIME).toBeTruthy()
    expect(chunked([line(1.2)], a)[0].marks[0] & SAME_TIME).toBe(0)
  })
})

it('a text is split at the words looked for', () => {
  expect(pieces('Time and TIME again', ['time'])).toEqual(['', 'Time', ' and ', 'TIME', ' again'])
  expect(pieces('a.b (c)', ['.', '('])).toEqual(['a', '.', 'b ', '(', 'c)'])
  expect(pieces('x', [])).toEqual(['x'])
})

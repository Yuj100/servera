import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { LogRecord } from '@/lib/types'
import { type FeedPage, LineFeed, type FeedQuery } from './lineFeed'

const now = Date.UTC(2026, 2, 4, 12)
const HOUR = 3_600_000

const record = (id: number, at: number): LogRecord => ({
  id,
  ts: new Date(at).toISOString(),
  serviceId: 's',
  service: 'api',
  deploymentId: null,
  replica: '',
  stream: 'stdout',
  level: 'info',
  message: `line ${id}`,
})

/** A store as the server has it: pages of a span, by cursor. */
function store(lines: LogRecord[]) {
  const asked: FeedPage[] = []
  let down = false
  let slow = Infinity
  const time = (v: string) => (/h$/.test(v) ? Date.now() - Number.parseInt(v) * HOUR : Date.parse(v))
  return {
    lines,
    asked,
    fail: (v: boolean) => (down = v),
    /** Answers from the n-th on take five seconds. */
    slowFrom: (n: number) => (slow = n),
    source: {
      page: (p: FeedPage) => {
        asked.push(p)
        if (down) return Promise.reject(new Error('gone'))
        const id = (c?: string) => Number(c?.split('_')[1])
        const inside = lines.filter((l) => Date.parse(l.ts) >= time(p.from) && (!p.until || Date.parse(l.ts) < time(p.until)))
        const found = inside.filter((l) => l.message.includes(p.q) && (p.before ? l.id < id(p.before) : p.after ? l.id > id(p.after) : true))
        const entries = p.after ? found.slice(0, p.limit) : found.slice(-p.limit)
        const answer = { entries, hasMore: found.length > entries.length }
        return asked.length >= slow ? new Promise<typeof answer>((done) => setTimeout(() => done(answer), 5000)) : Promise.resolve(answer)
      },
      line: (id: number) => Promise.resolve(lines.find((l) => l.id === id)),
    },
  }
}

const ids = (f: LineFeed) => f.get().lines.map((l) => l.id)
const settle = () => vi.advanceTimersByTimeAsync(0)
const later = (ms: number) => vi.advanceTimersByTimeAsync(ms)

/** `n` lines, the last of them `last` before now, `apart` between two. */
const written = (n: number, apart: number, last = 0) => Array.from({ length: n }, (_, i) => record(i + 1, now - last - (n - 1 - i) * apart))

let stop = () => {}
const open = (s: ReturnType<typeof store>, q: Partial<FeedQuery> = {}) => {
  const f = new LineFeed(s.source, { q: '', ...q })
  stop = f.subscribe(() => {})
  return f
}

describe('a feed of lines', () => {
  beforeEach(() => void vi.useFakeTimers({ now }))
  afterEach(() => {
    stop()
    vi.useRealTimers()
  })

  it('shows the last hour of a busy place', async () => {
    const f = open(store(written(1000, 2000)))
    await settle()
    expect(f.get()).toMatchObject({ status: 'ready', from: '1h', older: true, newer: false })
    expect(ids(f)).toHaveLength(300)
    expect(ids(f).at(-1)).toBe(1000)
  })

  it('looks further back in a quiet one, and names the shortest span that holds its lines', async () => {
    const f = open(store(written(12, 5 * HOUR)))
    await settle()
    expect(f.get()).toMatchObject({ from: '168h', older: false })
    expect(ids(f)).toHaveLength(12)
    stop()
    const g = open(store(written(12, 60_000)))
    await settle()
    expect(g.get()).toMatchObject({ from: '1h', older: false })
    expect(ids(g)).toHaveLength(12)
  })

  it('shows what it has while it looks further', async () => {
    const s = store(written(12, 5 * HOUR))
    s.slowFrom(2)
    const f = open(s)
    await settle()
    expect(f.get().status).toBe('loading')
    await later(500)
    expect(f.get()).toMatchObject({ status: 'ready', from: '1h', older: true })
    expect(ids(f)).toEqual([12])
    // The list asks for more at once; it is on its way already.
    void f.older()
    await later(5000)
    expect(ids(f)).toEqual([8, 9, 10, 11, 12])
    expect(s.asked).toHaveLength(3)
    await later(5000)
    expect(ids(f)).toHaveLength(12)
    await later(5000)
    expect(f.get()).toMatchObject({ from: '168h', older: false })
  })

  it('keeps what it has when looking further fails', async () => {
    const s = store(written(12, 5 * HOUR))
    s.slowFrom(2)
    const f = open(s)
    await later(500)
    s.fail(true)
    await later(5000)
    expect(f.get()).toMatchObject({ status: 'ready', older: true })
    expect(ids(f)).toEqual([8, 9, 10, 11, 12])
  })

  it('keeps to the span someone chose', async () => {
    const s = store(written(12, 5 * HOUR))
    const f = open(s, { from: '6h' })
    await settle()
    expect(f.get()).toMatchObject({ from: '6h', older: false })
    expect(ids(f)).toEqual([11, 12])
    await f.older()
    expect(s.asked).toHaveLength(1)
  })

  it('goes further back than the hour it began with as the reader does', async () => {
    const f = open(store(written(400, 15_000)))
    await settle()
    expect(f.get().from).toBe('1h')
    for (let i = 0; i < 5 && f.get().older; i++) await f.older()
    // All of them were written within a day.
    expect(f.get()).toMatchObject({ from: '24h', older: false })
    expect(ids(f)).toEqual(Array.from({ length: 400 }, (_, i) => i + 1))
  })

  it('follows what is written, and starts by itself when nothing was there', async () => {
    const s = store([])
    const f = open(s)
    await settle()
    // It says how far it has looked.
    expect(f.get()).toMatchObject({ status: 'ready', lines: [], from: '720h', older: false })
    s.lines.push(record(1, Date.now()))
    await later(2100)
    expect(ids(f)).toEqual([1])
    expect(f.get().from).toBe('1h')
    s.lines.push(record(2, Date.now()))
    await later(2100)
    expect(ids(f)).toEqual([1, 2])
  })

  it('does not follow a span that has ended', async () => {
    const s = store(written(100, 1000, HOUR))
    const f = open(s, { from: new Date(now - 2 * HOUR).toISOString(), until: new Date(now - HOUR / 2).toISOString() })
    await settle()
    await later(10_000)
    expect(s.asked).toHaveLength(1)
    expect(ids(f)).toHaveLength(100)
  })

  it('lets the oldest go while following, and nothing while someone reads', async () => {
    const s = store(written(300, 10))
    const f = open(s)
    await settle()
    let id = 300
    const write = async (n: number) => {
      for (let i = 0; i < n; i++) s.lines.push(record(++id, Date.now()))
      await later(2000)
    }
    for (let i = 0; i < 12; i++) await write(500)
    expect(f.get().lines.length).toBeLessThanOrEqual(6000)
    expect(f.get().older).toBe(true)
    expect(ids(f).at(-1)).toBe(id)
    f.reading(true)
    const first = ids(f)[0]
    for (let i = 0; i < 8; i++) await write(500)
    expect(ids(f)[0]).toBe(first)
    // It waits for a reader who is far behind, then goes on where they are.
    expect(f.get().newer).toBe(true)
    const behind = ids(f).at(-1)!
    expect(behind).toBeLessThan(id)
    await f.newer()
    expect(ids(f).at(-1)).toBe(behind + 500)
  })

  it('goes to the end when too much was written to read it all', async () => {
    const s = store(written(300, 10))
    const f = open(s)
    await settle()
    for (let i = 0; i < 5000; i++) s.lines.push(record(301 + i, now + 1))
    await later(2100)
    expect(ids(f)).toHaveLength(300)
    expect(ids(f).at(-1)).toBe(5300)
  })

  it('opens at a line, with what is around it', async () => {
    const f = open(store(written(2000, 2000)), { at: 700 })
    await settle()
    expect(f.get()).toMatchObject({ older: true, newer: true, start: 700 })
    expect(ids(f)[0]).toBe(401)
    expect(ids(f).at(-1)).toBe(1000)
    await f.newer()
    expect(ids(f).at(-1)).toBe(1500)
    // The hour before the line, which is of 11:16:40, and everything since.
    expect(f.get().from).toBe('2026-03-04T10:16:00.000Z')
    expect(f.get().until).toBeUndefined()
  })

  it('goes on to the newest line from the one it began at', async () => {
    const s = store(written(60, 60_000))
    const f = open(s, { at: 10 })
    await settle()
    expect(ids(f)).toHaveLength(60)
    s.lines.push(record(61, now + 500))
    await later(2100)
    expect(ids(f).at(-1)).toBe(61)
  })

  it('opens where a line is that the search does not find', async () => {
    const f = open(store(written(2000, 2000)), { q: 'line 1', at: 700 })
    await settle()
    // 1, 10 to 19, 100 to 199, then from 1000 on.
    expect(ids(f)).not.toContain(700)
    expect(f.get().start).toBe(199)
    expect(ids(f)).toContain(199)
    expect(ids(f)).toContain(1000)
  })

  it('leaves a chosen span that does not hold the line', async () => {
    const f = open(store(written(2000, 2000)), { from: '1h', at: 100 })
    await settle()
    expect(ids(f)).toContain(100)
    expect(f.get().from).not.toBe('1h')
    f.newest()
    await settle()
    expect(f.get().from).toBe('1h')
    expect(ids(f).at(-1)).toBe(2000)
  })

  it('opens at the end when the line is no longer kept', async () => {
    const f = open(store(written(1000, 2000)), { at: 99_999 })
    await settle()
    expect(ids(f).at(-1)).toBe(1000)
  })

  it('says when the server is gone, and when it is back', async () => {
    const s = store(written(100, 1000))
    const f = open(s)
    await settle()
    s.fail(true)
    await later(2100)
    expect(f.get().lost).toBe(false)
    await later(2000)
    expect(f.get()).toMatchObject({ lost: true, status: 'ready' })
    s.fail(false)
    await later(2000)
    expect(f.get().lost).toBe(false)
  })

  it('tries the first page again when asked', async () => {
    const s = store(written(100, 1000))
    s.fail(true)
    const f = open(s)
    await settle()
    expect(f.get().status).toBe('failed')
    s.fail(false)
    f.retry()
    await settle()
    expect(ids(f)).toHaveLength(100)
  })
})

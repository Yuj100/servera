import { describe, expect, it } from 'vitest'
import type { LogRecord } from '@/lib/types'
import { readAll, written } from './exportLines'

const record = (id: number, o: Partial<LogRecord> = {}): LogRecord => ({
  id,
  ts: `2026-03-04T12:00:0${id % 10}Z`,
  serviceId: 's1',
  service: 'api',
  deploymentId: null,
  replica: 'srv-api-0af3-0',
  stream: 'stdout',
  level: 'info',
  message: `line ${id}`,
  ...o,
})

describe('lines in a file', () => {
  const l = record(1, { level: 'error', message: '\u001b[31msaid "no",\nleft\u001b[0m', attributes: { status: 500 } })

  it('read as text, without colour codes', () => {
    expect(written([record(2), l], 'text')).toBe('2026-03-04T12:00:02Z api [info] line 2\n2026-03-04T12:00:01Z api [error] said "no",\nleft {"status":500}')
  })
  it('are one object a line as JSON', () => {
    const rows = written([l, record(2)], 'json').split('\n')
    expect(rows).toHaveLength(2)
    expect(JSON.parse(rows[0])).toMatchObject({ severity: 'error', attributes: { status: 500 }, tags: { serviceName: 'api', replica: 'srv-api-0af3-0' } })
  })
  it('keep quotes, commas and line breaks inside a cell', () => {
    expect(written([record(3, { message: 'a "b", c\nd', attributes: { x: 1 } })], 'csv')).toBe(
      'timestamp,service,level,message,attributes,deployment,replica\n2026-03-04T12:00:03Z,api,info,"a ""b"", c\nd","{""x"":1}",,srv-api-0af3-0',
    )
  })
})

describe('all lines of a search', () => {
  const lines = Array.from({ length: 25 }, (_, i) => record(i))
  const page = (before?: string) => {
    const found = lines.filter((l) => before === undefined || l.id < Number(before))
    const entries = found.slice(-10)
    return Promise.resolve({ entries, hasMore: found.length > 10, oldest: String(entries[0]?.id) })
  }
  it('are read back to the first, in order', async () => {
    const seen: number[] = []
    expect((await readAll(page, (n) => void seen.push(n))).map((l) => l.id)).toEqual(lines.map((l) => l.id))
    expect(seen).toEqual([10, 20, 25])
  })
  it('are no longer read once nobody waits for them', async () => {
    expect(await readAll(page, () => false)).toHaveLength(10)
  })
  it('stop at the most a file holds, keeping the newest', async () => {
    expect((await readAll(page, () => {}, 12)).map((l) => l.id)).toEqual(lines.slice(-12).map((l) => l.id))
  })
})

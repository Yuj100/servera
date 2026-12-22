import { describe, expect, it } from 'vitest'
import type { LogRecord, SeriesResult } from '@/lib/types'
import { failedLines, failedRequests, silentOnes, together } from './failures'

const times = ['2026-12-22T10:00:00Z', '2026-12-22T10:01:00Z', '2026-12-22T10:02:00Z']
const result = (metric: SeriesResult['metric'], values: Record<string, Array<number | null>>, at = times): SeriesResult => ({
  metric,
  since: at[0],
  step: '1m0s',
  times: at,
  series: Object.entries(values).map(([id, v]) => ({ id, name: id, values: v })),
  warnings: [],
})

describe('failedRequests', () => {
  it('counts them from the share that failed in each step', () => {
    const [api, ...rest] = failedRequests(result('requests', { api: [100, 50, 40], web: [10, 10, 10] }), result('errors', { api: [0, 20, null], web: [0, 0, 0] }))
    expect(rest).toEqual([])
    expect(api).toMatchObject({ serviceId: 'api', requests: '10 of 190 requests failed', at: times[1] })
  })
  it('says so when every one failed', () => {
    const all = (n: number) => failedRequests(result('requests', { api: [0, n, 0] }), result('errors', { api: [null, 100, null] }))[0].requests
    expect(all(38)).toBe('All 38 requests failed')
    expect(all(1)).toBe('The only request failed')
  })
  it('does not lose a failure whose requests were asked for a step earlier', () => {
    expect(failedRequests(result('requests', { api: [5, 5] }, times.slice(0, 2)), result('errors', { api: [0, 0, 50] }))[0]).toMatchObject({ requests: '1 of 10 requests failed', at: times[2] })
  })
})

const line = (id: number, serviceId: string, message: string, more: Partial<LogRecord> = {}): LogRecord => ({
  id,
  ts: `2026-12-22T10:00:${String(id).padStart(2, '0')}Z`,
  serviceId,
  service: serviceId,
  replica: `${serviceId}-0`,
  deploymentId: null,
  stream: 'stderr',
  level: 'error',
  message,
  ...more,
})

describe('failedLines', () => {
  it('passes over a web server that has no .env to give, and does not count it', () => {
    const asked = (id: number, path: string) => line(id, 'web', `2026/12/22 10:00:00 [error] 29#29: *1 open() "/usr/share/nginx/html/${path}" failed (2: No such file or directory), request: "GET /${path} HTTP/1.1"`)
    expect(failedLines([asked(1, '.env'), asked(2, '.git/config')])).toEqual([])
    expect(failedLines([asked(1, '.env'), line(2, 'web', 'no space left'), asked(3, 'logo.png')]).map((f) => f.errors)).toEqual(['2 errors'])
  })
  it('tells each service once, by its newest error', () => {
    const got = failedLines([line(1, 'api', 'old'), line(3, 'api', 'Error: refused\n    at connect (net.js:1)'), line(2, 'worker', 'no space left')])
    expect(got.map((f) => [f.service, f.words, f.errors])).toEqual([
      ['api', 'Error: refused', '2 errors'],
      ['worker', 'no space left', undefined],
    ])
  })
  it('takes the count of who counted them all', () => {
    expect(failedLines([line(1, 'api', 'x')], new Map([['api', 1204]]))[0].errors).toBe('1,204 errors')
  })
  it('begins with its words, not with the cross before them', () => {
    const words = (message: string) => failedLines([line(1, 'web', message)])[0].words
    expect(words(' ⨯ Error: fetch failed')).toBe('Error: fetch failed')
    expect(words('\n  ✖  \n"main" has no default export')).toBe('"main" has no default export')
  })
  it('reads a line that is only fields', () => {
    expect(failedLines([line(1, 'api', '{"code":"E42"}', { attributes: { code: 'E42' } })])[0].words).toBe('code=E42')
  })
})

describe('together', () => {
  it('tells a service once, by all that went wrong and the last time it did', () => {
    const requests = failedRequests(result('requests', { api: [10, 10, 10], web: [5, 5, 5] }), result('errors', { api: [10, 0, 0], web: [0, 0, 20] }))
    const got = together(requests, failedLines([line(30, 'api', 'refused'), line(5, 'worker', 'no space left')]))
    expect(got).toMatchObject([
      { service: 'web', requests: '1 of 15 requests failed', at: times[2] },
      { service: 'api', requests: '1 of 30 requests failed', words: 'refused', at: '2026-12-22T10:00:30Z' },
      { service: 'worker', words: 'no space left' },
    ])
    expect(got).toHaveLength(3)
  })
})

it('names each server that did not answer once', () => {
  expect(silentOnes(['hel1-b: did not answer in time', 'fsn1-a: server is offline', 'hel1-b: did not answer in time'])).toEqual(['fsn1-a', 'hel1-b'])
})

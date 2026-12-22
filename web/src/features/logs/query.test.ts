import { describe, expect, it } from 'vitest'
import type { LogRecord } from '@/lib/types'
import { fieldsIn, filterFor, lastWord, narrowed, readable, suggestions, taken, tokens, valuesIn, wordsIn } from './query'

describe('a search', () => {
  it('is read as the server reads it', () => {
    expect(tokens('a  "b c" @route:"/x y" -d')).toEqual(['a', '"b c"', '@route:"/x y"', '-d'])
  })
  it('marks the words it looks for, and only those', () => {
    expect(wordsIn('time "connection reset" @level:error -healthcheck OR timeout*late AND x')).toEqual(['connection reset', 'timeout', 'time', 'late', 'x'])
    expect(wordsIn('@level:error')).toEqual([])
  })
  it('takes a value a line has', () => {
    expect(filterFor('status', '200')).toBe('@status:200')
    expect(filterFor('service', 'my api', true)).toBe('-@service:"my api"')
    expect(filterFor('err', 'he said "no"\nand left')).toBe('@err:"he said *no*and left"')
    expect(filterFor('sql', 'x'.repeat(200))).toBe(`@sql:${'x'.repeat(80)}*`)
  })
  it('is narrowed in each of its ways, and once', () => {
    expect(narrowed('', '@a:1')).toBe('@a:1')
    expect(narrowed('timeout', '@a:1')).toBe('timeout @a:1')
    expect(narrowed('x OR y', '@a:1')).toBe('x @a:1 OR y @a:1')
    expect(narrowed('timeout @a:1', '@a:1')).toBe('timeout @a:1')
  })
  it('is not tried while a word of it is half written', () => {
    expect(['', 'time', '@level:error', 'a -@x:1', '"a b"'].map((t) => readable(t))).toEqual(Array(5).fill(true))
    expect(['@', '@lev', '@level:', '-', '-@level:', '"a b', '@x:"a b'].map((t) => readable(t))).toEqual(Array(7).fill(false))
  })
})

it('waits for the value of a tag that has begun', () => {
  const v = { services: ['api', 'api-jobs'], fields: () => [], valuesOf: (n: string) => (n === 'status' ? ['200'] : []) }
  expect(['@level:er', '-@service:ap', 'a @status:2', '@level:ERR'].map((t) => readable(t, v))).toEqual(Array(4).fill(false))
  expect(['@level:error', '@service:api', '@status:2*', '@status:404', '@route:/a', 'er', '@level:er '].map((t) => readable(t, v))).toEqual(Array(7).fill(true))
})

describe('suggestions', () => {
  const v = {
    services: ['api', 'worker', 'my api'],
    fields: () => ['route', 'status', 'level2'],
    valuesOf: (n: string) => (n === 'status' ? ['200', '404'] : []),
  }
  const of = (text: string) => suggestions(text, v).map((s) => s.text)

  it('begin with the errors, then the tags and the fields', () => {
    expect(of('')).toEqual(['@level:error', '@service:', '@level:', '@deployment:', '@replica:', '@route:', '@status:', '@level2:'])
    expect(of('timeout ')).not.toContain('@level:error')
  })
  it('follow the tag being written, then its values', () => {
    expect(of('@le')).toEqual(['@level:', '@level2:'])
    expect(of('x -@service:')).toEqual(['-@service:api', '-@service:worker', '-@service:"my api"'])
    expect(of('@status:4')).toEqual(['@status:404'])
    expect(of('@status:404')).toEqual([])
  })
  it('guess what a plain word may name', () => {
    expect(of('err')).toEqual(['@level:error'])
    expect(of('wo')).toEqual(['@service:worker'])
    expect(of('w')).toEqual([])
    expect(of('"api')).toEqual([])
  })
  it('take the place of the word', () => {
    expect(taken('x -@ser', { text: '-@service:', whole: false })).toBe('x -@service:')
    expect(taken('x -@service:a', { text: '-@service:api', whole: true })).toBe('x -@service:api ')
    expect(taken('@service:"my', { text: '@service:"my api"', whole: true })).toBe('@service:"my api" ')
    expect(lastWord('a "b c')).toBe('"b c')
  })
  it('leave out the services of a single one', () => {
    expect(suggestions('', { ...v, services: [] }).map((s) => s.text)).not.toContain('@service:')
  })
})

it('the lines at hand say which fields there are, and their values', () => {
  const line = (attributes?: Record<string, unknown>, replica = 'srv-api-0af3-0') => ({ attributes, replica, deploymentId: 'd1', stream: 'stdout' }) as LogRecord
  const lines = [line({ status: 200, route: '/a', req: { id: 1 } }), line({ status: 404, ok: false }, 'srv-api-0af3-1'), line({ status: 200 }), line()]
  expect(fieldsIn(lines)).toEqual(['ok', 'req', 'route', 'status'])
  expect(valuesIn(lines, 'status')).toEqual(['200', '404'])
  expect(valuesIn(lines, 'replica')).toEqual(['srv-api-0af3-0', 'srv-api-0af3-1'])
  expect(valuesIn(lines, 'req')).toEqual([])
})

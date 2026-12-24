import { expect, test } from 'vitest'
import type { CronRun } from '@/lib/types'
import { fellApart, nextLook, printed, runWords } from './runs'

const run = (r: Partial<CronRun>): CronRun => ({
  id: 'r',
  serviceId: 's',
  environmentId: 'e',
  trigger: 'schedule',
  status: 'succeeded',
  exitCode: 0,
  output: '',
  startedAt: '2026-12-21T03:00:00Z',
  finishedAt: '2026-12-21T03:00:12Z',
  ...r,
})

test('how a run went', () => {
  expect(runWords(run({}))).toEqual({ title: 'Finished in 12 s' })
  expect(runWords(run({ status: 'running', finishedAt: undefined }))).toEqual({ title: 'Running' })
  expect(runWords(run({ status: 'skipped', detail: 'the previous run was still running' }))).toEqual({ title: 'Skipped', note: 'The one before it was still running' })
})

test('why one failed: its own words first', () => {
  const failed = { status: 'failed', exitCode: 1, detail: 'exited with code 1' } as const
  expect(runWords(run({ ...failed, detail: 'exited with code 1; it last printed: ValueError: no such table' }))).toEqual({ title: 'Failed after 12 s', note: 'ValueError: no such table' })
  expect(runWords(run(failed))).toEqual({ title: 'Failed after 12 s', note: 'Exit code 1' })
  expect(runWords(run({ ...failed, exitCode: 137, detail: 'exited with code 137; it last printed: Loading' })).note).toBe('It was killed, usually for lack of memory')
  expect(runWords(run({ ...failed, exitCode: undefined, detail: 'the server is not connected' }))).toEqual({ title: 'Failed', note: 'The server is not connected' })
})

test('what it printed', () => {
  expect(printed('…\nfour\nfive')).toEqual({ text: 'four\nfive', cut: true })
  expect(printed('…end of it\n\nHTTP 200 in 0.1 s')).toEqual({ text: '…end of it\n\nHTTP 200 in 0.1 s', cut: true })
  expect(printed('one\ntwo')).toEqual({ text: 'one\ntwo', cut: false })
})

test('when to look again', () => {
  const now = Date.parse('2026-12-21T02:59:50Z')
  expect(nextLook(undefined, now)).toBe(30_000)
  expect(nextLook({ runs: [run({ status: 'running' })] }, now)).toBe(2000)
  expect(nextLook({ runs: [run({})], nextRunAt: '2026-12-21T03:00:00Z' }, now)).toBe(11_500)
  expect(nextLook({ runs: [run({})], nextRunAt: '2026-12-21T02:59:00Z' }, now)).toBe(1500)
  expect(nextLook({ runs: [run({})], nextRunAt: '2026-12-21T09:00:00Z' }, now)).toBe(30_000)
})

test('when the older ones have to be read again', () => {
  const [a, b, c] = ['a', 'b', 'c'].map((id) => run({ id }))
  expect(fellApart([c, b], [b, a])).toBe(false)
  expect(fellApart([c], [b, a])).toBe(true)
  // The one that ran when they were read has ended, too long ago to be among the newest.
  expect(fellApart([c, b], [{ ...a, status: 'running' }, b])).toBe(true)
  expect(fellApart([{ ...a, status: 'running' }, c], [{ ...a, status: 'running' }, b])).toBe(false)
})

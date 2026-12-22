import { expect, test } from 'vitest'
import { absoluteDate, absoluteTime, bytes, clockTime, cores, count, dayInWords, dayTime, duration, latency, monthYear, percent, perMinute, relativeTime, short, span, stopwatch, who } from './format'
import words from './words.json'

// A local time, so the test reads the same in every time zone.
const at = new Date(2026, 2, 4, 17, 5, 9).toISOString()

test('writes dates with the day before the month and a 24-hour clock', () => {
  expect(absoluteTime(at)).toBe('4 Mar 2026, 17:05:09')
  expect(absoluteTime(at, { seconds: false })).toBe('4 Mar 2026, 17:05')
  expect(clockTime(at)).toBe('17:05:09')
  expect(clockTime(at, { seconds: false })).toBe('17:05')
  expect(dayTime(at)).toBe('4 Mar, 17:05')
  expect(monthYear(at)).toBe('March 2026')
  expect(absoluteDate('2034-04-30', 'UTC')).toBe('30 Apr 2034')
  expect(relativeTime(at, new Date(2026, 5, 1).getTime())).toBe('4 Mar 2026')
})

test('writes recent times without abbreviation stops', () => {
  const now = new Date(at).getTime()
  expect(relativeTime(new Date(now - 3 * 60_000).toISOString(), now)).toBe('3 min ago')
  expect(relativeTime(new Date(now - 2 * 3_600_000).toISOString(), now)).toBe('2 hr ago')
})

// The same cases the server, the command line and the apps are held to (internal/words/words.json).
test('writes numbers as every part of Servera does', () => {
  const now = Date.UTC(2026, 2, 4, 12)
  for (const c of words.format.ago) expect(relativeTime(new Date(now - c.seconds * 1000).toISOString(), now), `${c.seconds} s ago`).toBe(c.text)
  for (const c of words.format.duration) expect(duration(c.ms), `${c.ms} ms`).toBe(c.text)
  for (const c of words.format.bytes) expect(bytes(c.bytes), `${c.bytes} bytes`).toBe(c.text)
  for (const c of words.format.percent) expect(percent(c.value), `${c.value} percent`).toBe(c.text)
  for (const c of words.format.latency) expect(latency(c.ms), `${c.ms} ms`).toBe(c.text)
  for (const c of words.format.count) expect([count(c.value), short(c.value)]).toEqual([c.text, c.short])
})

test('writes what is ahead, a share of a core, and what is missing', () => {
  const now = Date.UTC(2026, 2, 4, 12)
  expect(relativeTime(new Date(now + 3 * 3_600_000).toISOString(), now)).toBe('in 3 hr')
  expect(relativeTime(new Date(now + 26 * 3_600_000).toISOString(), now)).toBe('tomorrow')
  expect([cores(0), cores(0.004), cores(0.04), cores(1.5)]).toEqual(['0 vCPU', '<0.01 vCPU', '0.04 vCPU', '1.5 vCPU'])
  expect([relativeTime(undefined), bytes(null), percent(NaN)]).toEqual(['—', '—', '—'])
})

test('names a day inside a sentence', () => {
  const now = new Date(2026, 11, 22, 14).getTime()
  const day = (y: number, m: number, d: number) => dayInWords(new Date(y, m, d, 9).toISOString(), now)
  expect([day(2026, 11, 22), day(2026, 11, 21), day(2026, 11, 12), day(2025, 2, 4)]).toEqual(['today', 'yesterday', '12 December', '4 March 2025'])
})

test('a clock that runs counts minutes, then hours', () => {
  expect([0, 900, 42_000, 725_400, 3_725_000, -500].map(stopwatch)).toEqual(['0:00', '0:00', '0:42', '12:05', '1:02:05', '0:00'])
})

test('says how long something has held in one unit, rounded down', () => {
  const now = Date.UTC(2026, 2, 4, 12)
  const since = (minutes: number) => span(new Date(now - minutes * 60_000).toISOString(), now)
  const day = 24 * 60
  expect([0, 48, 61, 23.9 * 60, day, 12 * day, 31 * day, 364 * day, 365 * day, 800 * day].map(since)).toEqual(['just now', '48 min', '1 hr', '23 hr', '1 day', '12 days', '1 month', '11 months', '1 year', '2 years'])
  expect(span(undefined)).toBe('')
})

test('writes a rate by the minute', () => {
  expect([0, 0.04, 0.4, 12, 1250].map(perMinute)).toEqual(['0/min', '<0.1/min', '0.4/min', '12/min', '1,250/min'])
})

test('names a few services and counts many', () => {
  expect([['api'], ['api', 'web'], ['api', 'web', 'worker'], ['a', 'b', 'c', 'd']].map(who)).toEqual(['api', 'api and web', 'api, web and worker', '4 services'])
})

import { afterEach, beforeEach, expect, test, vi } from 'vitest'

class FakeSource {
  static CLOSED = 2
  static all: FakeSource[] = []
  readyState = 0
  onopen?: () => void
  onerror?: () => void
  constructor() {
    FakeSource.all.push(this)
  }
  opens() {
    this.readyState = 1
    this.onopen?.()
  }
  breaks(refused = false) {
    this.readyState = refused ? 2 : 0
    this.onerror?.()
  }
  close() {
    this.readyState = 2
  }
}

const events = () => {
  const on = new Map<string, Set<() => void>>()
  return {
    addEventListener: (t: string, l: () => void) => void on.set(t, (on.get(t) ?? new Set()).add(l)),
    removeEventListener: (t: string, l: () => void) => void on.get(t)?.delete(l),
    tell: (t: string) => on.get(t)?.forEach((l) => l()),
  }
}

const held = () => FakeSource.all.filter((s) => s.readyState !== 2)
let doc: ReturnType<typeof events> & { hidden: boolean }
let win: ReturnType<typeof events>
let answers = true

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetModules()
  FakeSource.all = []
  answers = true
  doc = { ...events(), hidden: false }
  win = events()
  vi.stubGlobal('document', doc)
  vi.stubGlobal('window', win)
  vi.stubGlobal('EventSource', FakeSource)
  vi.stubGlobal('fetch', async () => {
    if (!answers) throw new TypeError('Failed to fetch')
    return { status: 200 }
  })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const show = (on: boolean) => {
  doc.hidden = !on
  doc.tell('visibilitychange')
}

test('a tab nobody sees, and a page that was left, hold no connection', async () => {
  const { openStream } = await import('./stream')
  const end = openStream('/x', () => {})
  expect(held()).toHaveLength(1)
  show(false)
  expect(held()).toHaveLength(0)
  show(true)
  expect(held()).toHaveLength(1)
  win.tell('pagehide')
  expect(held()).toHaveLength(0)
  win.tell('pageshow')
  expect(held()).toHaveLength(1)
  end()
  show(false)
  show(true)
  expect(held()).toHaveLength(0)
})

test('whoever listens hears that something may have been missed', async () => {
  const { openStream } = await import('./stream')
  const heard: (number | undefined)[] = []
  openStream('/x', () => {}, { open: (until) => heard.push(until) })
  FakeSource.all[0].opens()
  show(false)
  show(true)
  FakeSource.all[1].opens()
  FakeSource.all[1].breaks()
  FakeSource.all[1].opens()
  expect(heard).toEqual([undefined, Date.now(), Infinity])
})

test('a stream that broke finds out whether anybody answers, and is back with the first answer', async () => {
  const { openStream } = await import('./stream')
  const { nobodyAnswers } = await import('./answers')
  openStream('/x', () => {})
  FakeSource.all[0].opens()
  answers = false
  FakeSource.all[0].breaks(true)
  expect(nobodyAnswers()).toBe(false)
  await vi.advanceTimersByTimeAsync(1000)
  expect(nobodyAnswers()).toBe(true)
  answers = true
  await vi.advanceTimersByTimeAsync(3000)
  expect(nobodyAnswers()).toBe(false)
  expect(held()).toHaveLength(1)
})

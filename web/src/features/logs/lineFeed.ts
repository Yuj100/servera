import type { LogPage, LogRecord } from '@/lib/types'
import { backMs, covers, type Span } from './range'

/** What is read: which lines, from when to when. */
export interface FeedQuery {
  q: string
  /** A span back from now ("6h") or a time. Without one the feed looks back as far as it needs to. */
  from?: string
  until?: string
  /** Begins where this line is instead of at the newest. The line itself is there when the search finds it. */
  at?: number
}

export interface FeedPage {
  q: string
  from: string
  until?: string
  before?: string
  after?: string
  limit: number
}

export interface FeedSource {
  page: (p: FeedPage) => Promise<LogPage>
  /** One line by its number, wherever it is; nothing once it is no longer kept. */
  line: (id: number) => Promise<LogRecord | undefined>
}

export interface FeedState {
  status: 'loading' | 'ready' | 'failed'
  error?: unknown
  lines: LogRecord[]
  /** The span the lines are from. */
  from: string
  until?: string
  /** There is more before the first line, and after the last. */
  older: boolean
  newer: boolean
  /** The server has stopped answering; the feed goes on asking. */
  lost: boolean
  /** The line that is, or comes just before, the one it began at. */
  start?: number
}

/**
 * How far a feed looks back by itself, from now or from the line it begins at: a busy place shows its
 * last hour, a quiet one its week, or its month where the installation keeps one.
 */
const BACK = ['1h', '24h', '168h', '720h']
/** With fewer lines than this a feed looks further. */
const ENOUGH = 40
/** Looking further may take this long; then what there is shows, and the rest is added above it. */
const PATIENCE = 400
const PAGE = 300
const CATCH_UP = 500
const EVERY = 2000
/** Lines kept while following: above the first number the oldest are let go, down to the second. */
const MANY = 6000
const KEEP = 5000
/** Lines that may gather below someone who reads further up; then the feed waits for them. */
const AHEAD = 2000

const cursor = (l: LogRecord, step = 0) => `${l.ts}_${l.id + step}`
const sleep = (ms: number) => new Promise<undefined>((done) => setTimeout(done, ms))

interface Found {
  reach: number
  span: Span
  lines: LogRecord[]
  older: boolean
  newer: boolean
  start?: number
}

let made = 0

/**
 * The lines of one search: the newest first, older and newer ones as the reader comes to them, and
 * new ones as they are written. A span someone chose is kept to; without one it grows as the reader
 * goes back. It lives outside React, so what it asks for does not depend on what is drawn.
 */
export class LineFeed {
  readonly id = ++made
  readonly query: FeedQuery
  private state: FeedState
  private readonly source: FeedSource
  private readonly heard = new Set<() => void>()
  /** Whatever was asked in an earlier turn no longer matters. */
  private turn = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private busy = { older: false, newer: false }
  private away = false
  private gathered = 0
  private silent = 0
  /** Whether the span is the chosen one; else how far it has looked by itself, and before which moment. */
  private chosen: boolean
  private reach = 0
  private centre: number | undefined

  constructor(source: FeedSource, query: FeedQuery) {
    this.source = source
    this.query = query
    this.chosen = !!query.from
    this.state = { status: 'loading', lines: [], from: query.from ?? BACK[0], until: query.until, older: false, newer: false, lost: false }
  }

  get = () => this.state

  subscribe = (changed: () => void) => {
    this.heard.add(changed)
    if (this.heard.size === 1) void this.begin()
    return () => {
      this.heard.delete(changed)
      if (this.heard.size === 0) this.stop()
    }
  }

  /** The first page again, after it could not be read. */
  retry = () => void this.begin()

  /** Whether someone reads further up: nothing they read is taken away then. */
  reading = (away: boolean) => {
    if (away !== this.away) this.gathered = 0
    this.away = away
  }

  older = async () => {
    if (!this.state.older || this.busy.older || !this.state.lines.length) return
    this.busy.older = true
    const turn = this.turn
    try {
      const before = cursor(this.state.lines[0])
      let reach = this.reach
      let page = await this.ask({ before })
      // Nothing left in this span: one that holds an older line, if there is one.
      while (turn === this.turn && !page.entries.length && !page.hasMore && this.canWiden(reach)) {
        page = await this.ask({ before, ...this.span(++reach) })
      }
      if (turn !== this.turn) return
      if (!page.entries.length) return this.set({ older: page.hasMore })
      this.reach = reach
      this.set({ ...this.span(reach), lines: [...page.entries, ...this.state.lines], older: page.hasMore || this.canWiden(reach) })
    } catch {
      // The next scroll asks again.
    } finally {
      if (turn === this.turn) this.busy.older = false
    }
  }

  newer = async () => {
    if (this.state.newer) await this.follow()
  }

  /** Leaves what is on display for the end of the span. */
  newest = () => void this.begin(true)

  private set(patch: Partial<FeedState>) {
    this.state = { ...this.state, ...patch }
    for (const changed of this.heard) changed()
  }

  private ask(o: Partial<FeedPage>) {
    return this.source.page({ q: this.query.q, from: this.state.from, until: this.state.until, limit: PAGE, ...o })
  }

  /** Whether it may look further than this, which is only when nobody said how far. */
  private canWiden(reach: number) {
    return !this.chosen && reach < BACK.length - 1
  }

  private span(reach: number): Span {
    const { from, until } = this.query
    if (from && this.chosen) return { from, until }
    if (this.centre === undefined) return { from: BACK[reach] }
    const minute = Math.floor((this.centre - backMs(BACK[reach])) / 60_000) * 60_000
    return { from: new Date(minute).toISOString() }
  }

  /** The first lines of a span: its newest, or the ones on both sides of the line it begins at. */
  private async first(reach: number, at: LogRecord | undefined): Promise<Found> {
    const span = this.span(reach)
    const [page, rest] = at ? await Promise.all([this.ask({ ...span, before: cursor(at, 1) }), this.ask({ ...span, after: cursor(at) })]) : [await this.ask(span), undefined]
    const lines = rest ? [...page.entries, ...rest.entries] : page.entries
    return { reach, span, lines, older: page.hasMore, newer: rest?.hasMore ?? false, start: rest && (page.entries.at(-1) ?? rest.entries[0])?.id }
  }

  private show(f: Found) {
    this.reach = f.reach
    this.silent = 0
    // Without a line it says how far it has looked.
    const span = f.lines.length ? f.span : this.span(f.reach)
    this.set({ status: 'ready', error: undefined, lost: false, lines: f.lines, from: span.from, until: span.until, older: f.older || (f.lines.length > 0 && this.canWiden(f.reach)), newer: f.newer, start: f.start })
  }

  private stop() {
    this.turn++
    clearTimeout(this.timer)
  }

  private async begin(end = false) {
    this.stop()
    const turn = this.turn
    this.busy = { older: false, newer: false }
    this.reach = 0
    this.gathered = 0
    if (this.state.status === 'failed') this.set({ status: 'loading' })
    try {
      const at = this.query.at === undefined || end ? undefined : await this.source.line(this.query.at)
      this.centre = at && Date.parse(at.ts)
      const { from, until } = this.query
      this.chosen = !!from && (!at || covers({ from, until }, Date.parse(at.ts)))
      let found = await this.first(0, at)
      let reach = 0
      while (turn === this.turn && found.lines.length < ENOUGH && !found.older && !found.newer && this.canWiden(reach)) {
        const further = this.first(++reach, at)
        try {
          if (found.lines.length && !(await Promise.race([further, sleep(PATIENCE)])) && turn === this.turn) {
            this.busy.older = true
            this.show(found)
          }
          const more = await further
          // The span it is called by is the shortest that holds all of them.
          found = more.lines.length > found.lines.length ? more : { ...found, reach }
        } catch (error) {
          if (!found.lines.length) throw error
          break
        }
      }
      if (turn !== this.turn) return
      this.busy.older = false
      this.show(found)
      this.wait()
    } catch (error) {
      if (turn === this.turn) this.set({ status: 'failed', error })
    }
  }

  /** What comes after the last line: further down in the span, or written since. */
  private async follow() {
    if (this.busy.newer) return
    this.busy.newer = true
    const turn = this.turn
    const last = this.state.lines.at(-1)
    try {
      const page = await this.ask(last ? { after: cursor(last), limit: CATCH_UP } : {})
      if (turn !== this.turn) return
      this.silent = 0
      // Too much was written meanwhile to read all of it: go on from the end.
      if (last && page.hasMore && !this.away && !this.state.newer) return void this.begin(true)
      const patch: Partial<FeedState> = this.state.lost ? { lost: false } : {}
      if (page.entries.length) {
        let lines = [...this.state.lines, ...page.entries]
        if (this.away) this.gathered += page.entries.length
        else if (lines.length > MANY) {
          lines = lines.slice(-KEEP)
          patch.older = true
        }
        patch.lines = lines
        if (!last) {
          this.reach = 0
          Object.assign(patch, this.span(0), { older: page.hasMore || this.canWiden(0) })
        }
      }
      if (last && page.hasMore !== this.state.newer) patch.newer = page.hasMore
      if (Object.keys(patch).length) this.set(patch)
    } catch {
      // One answer may go missing without a word about it.
      if (turn === this.turn && ++this.silent > 1 && !this.state.lost) this.set({ lost: true })
    } finally {
      if (turn === this.turn) this.busy.newer = false
    }
  }

  /** A span that ends now is followed, unless nobody looks or the reader is far behind. */
  private wait() {
    clearTimeout(this.timer)
    if (this.state.until) return
    const turn = this.turn
    this.timer = setTimeout(async () => {
      if (this.away && this.gathered >= AHEAD && !this.state.newer) this.set({ newer: true })
      const asleep = typeof document !== 'undefined' && document.hidden
      if (!asleep && !(this.away && this.state.newer)) await this.follow()
      if (turn === this.turn) this.wait()
    }, EVERY)
  }
}

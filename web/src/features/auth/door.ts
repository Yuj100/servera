import { useLayoutEffect, type RefObject } from 'react'
import { MARK_HALVES } from '@/app/mark'
import { opening } from '@/app/opening'
import { MarkPicture } from '@/components/markPicture'
import { MARK_MIDDLE, mix, smooth, type View } from '@/components/markRoad'

/** How long the mark takes from the window to its place in the bar. */
const STEP_BACK = 950
/** The page that is left goes first (experience.md: out, 140 ms). */
const OUT = 140

const wait = (ms: number) => new Promise<void>((done) => setTimeout(done, ms))
/** The time of the next frame; a window that is covered or minimised draws none, and goes on all the same. */
const frame = () => Promise.race([new Promise<number>(requestAnimationFrame), wait(120).then(() => performance.now())])

/**
 * One picture stands behind the first pages of an installation and outlives them, so going from one to the
 * next changes only the words on it. It lies under the app; for the way in it comes above it.
 */
class Door {
  readonly layer = document.createElement('div')
  readonly picture: MarkPicture
  pages = 0
  leaving = false
  private readonly ground = document.createElement('div')

  constructor() {
    this.layer.setAttribute('aria-hidden', 'true')
    this.layer.className = 'pointer-events-none fixed inset-0 -z-10 overflow-hidden text-fg'
    this.ground.className = 'absolute inset-0 bg-bg'
    this.ground.style.opacity = '0'
    this.layer.append(this.ground)
    document.body.append(this.layer)
    this.picture = new MarkPicture(this.layer)
  }

  /** Covers the page with the ground the picture stands on, or gives it back. */
  async cover(on: boolean, ms: number) {
    if (on) this.layer.style.zIndex = '90'
    this.ground.animate({ opacity: on ? [0, 1] : [1, 0] }, { duration: ms, easing: 'ease' })
    this.ground.style.opacity = on ? '1' : '0'
    await wait(ms)
    if (!on) this.layer.style.zIndex = ''
  }

  /** The mark steps back until it stands at `place`, and the page under it appears. */
  async stepBack(place?: SVGSVGElement) {
    const { view: from, width, height } = this.picture
    const r = place?.getBoundingClientRect()
    // Where there is no mark to become, it goes a little and fades.
    const to: View = r ? { x: r.x + r.width / 2, y: r.y + r.height / 2, unit: r.width / place!.viewBox.baseVal.width } : { ...from, unit: from.unit * 0.9 }
    const mark = solidMark()
    if (place) {
      place.style.visibility = 'hidden'
      this.layer.append(mark.svg)
    }
    const began = performance.now()
    for (let t = 0; t < 1; ) {
      t = Math.min(1, Math.max(0, ((await frame()) - began) / STEP_BACK))
      const s = stepBack(t, from, to, width, height)
      this.ground.style.opacity = String(s.ground)
      this.picture.direct({ view: s.view, solid: place ? s.solid : 0, opacity: place ? s.dots : s.ground, clearing: s.clearing })
      mark.at(s.view, s.mark)
    }
    if (place) place.style.visibility = ''
  }

  end() {
    this.picture.end()
    this.layer.remove()
  }
}

/** The mark itself, over the dots: they turn into it, and it is what lands. */
function solidMark() {
  const ns = 'http://www.w3.org/2000/svg'
  const svg = document.createElementNS(ns, 'svg')
  svg.setAttribute('class', 'absolute inset-0 size-full fill-current opacity-0')
  const g = document.createElementNS(ns, 'g')
  for (const d of MARK_HALVES) {
    const path = document.createElementNS(ns, 'path')
    path.setAttribute('d', d)
    g.append(path)
  }
  svg.append(g)
  return {
    svg,
    at({ x, y, unit }: View, opacity: number) {
      g.setAttribute('transform', `translate(${x - MARK_MIDDLE * unit} ${y - MARK_MIDDLE * unit}) scale(${unit})`)
      svg.style.opacity = String(opacity)
    },
  }
}

/** From 0 to 1 at an even pace, after `start` of the time to gather speed and with `stop` of it to lose it. */
function glide(t: number, start: number, stop: number) {
  const pace = 1 / (1 - (start + stop) / 2)
  if (t < start) return (pace * t * t) / (2 * start)
  if (t < 1 - stop) return pace * (t - start / 2)
  return 1 - (pace * (1 - t) ** 2) / (2 * stop)
}

/**
 * The way from standing on the mark's road to the mark in the bar, at `t` from 0 to 1. The mark steps
 * back until it stands whole in the middle of the window, its dots turn solid, the page appears around
 * it, and it goes to its place.
 */
export function stepBack(t: number, from: View, to: View, width: number, height: number) {
  const back = glide(t, 0.35, 0.25)
  const up = glide(Math.max(0, (t - 0.25) / 0.75), 0.45, 0.55)
  // Sideways ahead of up: it comes to its place from below, not across the name beside it.
  const aside = 1 - (1 - up) ** 2
  const unit = from.unit * (to.unit / from.unit) ** back
  // It shrinks towards a point, which goes from the middle of the window to the place in the bar.
  const near = (unit - to.unit) / (from.unit - to.unit)
  const middle = { x: width / 2, y: height / 2 }
  return {
    view: {
      x: mix(middle.x, to.x, aside) + (from.x - middle.x) * near,
      y: mix(middle.y, to.y, up) + (from.y - middle.y) * near,
      unit,
    },
    solid: smooth(0.06, 0.4, back),
    mark: smooth(0.28, 0.42, back),
    dots: 1 - smooth(0.42, 0.52, back),
    clearing: 1 - smooth(0, 0.22, t),
    ground: 1 - smooth(0.38, 0.85, back),
  }
}

let door: Door | undefined

/** Shows the picture behind the page as long as it is there, its dots clear of the page's content. */
export function useDoor(content: RefObject<HTMLElement | null>, shown = true) {
  useLayoutEffect(() => {
    if (!shown) return
    door ??= new Door()
    const mine = door
    mine.pages++
    mine.layer.hidden = false
    mine.picture.keepAwayFrom(content.current ?? undefined)
    return () => {
      if (--mine.pages > 0 || mine.leaving) return
      mine.layer.hidden = true
      // The next page goes on with the same picture; without one it ends.
      setTimeout(() => {
        if (mine.pages > 0 || mine.leaving || door !== mine) return
        mine.end()
        door = undefined
      }, 500)
    }
  }, [content, shown])
}

/**
 * Goes through the door: `go` opens a page of the product under the picture, then the mark steps back from
 * the window to its place in the bar. Without a picture, or with reduced motion, it only opens the page.
 */
export async function goThrough(go: () => Promise<unknown>) {
  const mine = door
  if (!mine || mine.leaving || !mine.picture.moves) {
    await go()
    return
  }
  mine.leaving = true
  try {
    await mine.cover(true, OUT)
    // The mark comes to the bar open.
    opening.seen = true
    await go()
    // Drawn once before it is shown, so that the way in has the browser to itself.
    for (let i = 0; i < 60 && !mine.pages && !document.querySelector('[data-logo]'); i++) await frame()
    await frame()
    await frame()
    if (!mine.pages) {
      await mine.stepBack([...document.querySelectorAll<SVGSVGElement>('svg[data-logo]')].find((el) => el.getBoundingClientRect().width > 0))
      return
    }
  } finally {
    mine.leaving = false
    // It could not open: the picture is behind the page again.
    if (mine.pages) void mine.cover(false, 220)
    else {
      mine.end()
      if (door === mine) door = undefined
    }
  }
}

import { clockTime, shortDate } from '@/lib/format'
import type { MetricPoint } from '@/lib/types'
import type { Measure } from './node'

/** One measured moment, as a share of the most there can be (0 to 1). */
export interface Moment {
  at: number
  value: number
}

/** What a measure was at each moment it was measured. */
export function moments(points: MetricPoint[], measure: Measure): Moment[] {
  const share = (p: MetricPoint): number | undefined =>
    measure === 'cpu'
      ? p.cpuPercent / 100
      : measure === 'memory'
        ? p.memoryTotal
          ? p.memoryBytes / p.memoryTotal
          : undefined
        : p.diskTotal && p.diskFree != null
          ? 1 - p.diskFree / p.diskTotal
          : undefined
  return points.flatMap((p) => {
    const value = share(p)
    return value == null || !Number.isFinite(value) ? [] : [{ at: new Date(p.ts).getTime(), value: Math.min(1, Math.max(0, value)) }]
  })
}

/** The measurement closest to a time. */
export const nearest = (list: Moment[], t: number): Moment | undefined => list.reduce<Moment | undefined>((best, m) => (best && Math.abs(best.at - t) <= Math.abs(m.at - t) ? best : m), undefined)

/** The line's pieces: a span in which nothing was measured stays empty. */
export function pieces(list: Moment[], step: number): Moment[][] {
  const out: Moment[][] = []
  list.forEach((m, i) => {
    if (i === 0 || m.at - list[i - 1].at > step * 2.5) out.push([])
    out[out.length - 1].push(m)
  })
  return out
}

/** The usual time between two measurements. */
export function usualStep(list: Moment[]): number {
  const gaps = list.slice(1).map((m, i) => m.at - list[i].at)
  return gaps.sort((a, b) => a - b)[Math.floor(gaps.length / 2)] ?? 0
}

/**
 * From when to when it is drawn: the range that was asked for. A measurement stands for the time
 * around it, so a line that has something of its first and last moments reaches both edges.
 */
export function drawn(list: Moment[], step: number, from: number, to: number): [number, number] {
  if (list.length < 2) return [from, to]
  const [first, last] = [list[0].at, list[list.length - 1].at]
  return [first - from < step * 2 ? first : from, to - last < step * 2.5 ? last : to]
}

/**
 * The top of the scale, as a share: the smallest round amount that leaves the peak some room, such as
 * 200 GB of 911 GB, or all there is. Without the bytes there are, a round percentage.
 */
export function scaleTop(list: Moment[], bytes?: number): number {
  const whole = bytes || 100
  // An idle server's line does not fill the chart with its noise.
  const least = Math.max(0.05, list.reduce((m, p) => Math.max(m, p.value), 0) * 1.25) * whole
  const unit = bytes ? 1024 ** Math.floor(Math.log(least) / Math.log(1024)) : 1
  const round = [1, 2, 5, 10, 20, 50, 100, 200, 500].find((r) => r * unit >= least) ?? 1024
  return Math.min(1, (round * unit) / whole)
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE

/** Round moments of the clock between two times, and how they are written. */
export function clockMarks(from: number, to: number): Array<{ at: number; label: string }> {
  const span = to - from
  const out: Array<{ at: number; label: string }> = []
  const d = new Date(from)
  if (span <= 2 * HOUR) {
    d.setMinutes(Math.ceil((d.getMinutes() + 1) / 15) * 15, 0, 0)
    for (; d.getTime() < to; d.setMinutes(d.getMinutes() + 15)) out.push({ at: d.getTime(), label: clockTime(d.toISOString(), { seconds: false }) })
  } else if (span <= 48 * HOUR) {
    d.setHours(Math.ceil((d.getHours() + 1) / 6) * 6, 0, 0, 0)
    for (; d.getTime() < to; d.setHours(d.getHours() + 6)) out.push({ at: d.getTime(), label: clockTime(d.toISOString(), { seconds: false }) })
  } else {
    d.setHours(24, 0, 0, 0)
    for (; d.getTime() < to; d.setDate(d.getDate() + 1)) out.push({ at: d.getTime(), label: shortDate(d.toISOString()) })
  }
  return out
}

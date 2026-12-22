// How full a volume was over a range: what of it was measured, how it grew, and the shape of its line.

export interface Usage {
  /** What was measured, in order. */
  points: Array<{ t: number; v: number }>
  /** The points in runs: a run ends where a measurement is missing. */
  runs: Array<Array<{ t: number; v: number }>>
  /** From the first to the last point; undefined with fewer than two. */
  growth?: number
}

export function usageOf(times: readonly string[], values: ReadonlyArray<number | null>): Usage {
  const runs: Usage['runs'] = []
  let open = false
  times.forEach((iso, i) => {
    const v = values[i]
    if (v == null) {
      open = false
      return
    }
    if (!open) runs.push([])
    open = true
    runs[runs.length - 1].push({ t: Date.parse(iso), v })
  })
  const points = runs.flat()
  return { points, runs, growth: points.length > 1 ? points[points.length - 1].v - points[0].v : undefined }
}

const STEPS = [1, 2, 3, 4, 5, 8, 10, 15, 20, 30, 40, 50, 60, 80, 100, 150, 200, 300, 400, 500, 600, 800, 1024]

/** A round size a little above `max`, for the line across the top of the chart. */
export function roundSize(max: number): number {
  let unit = 1
  while (max / unit >= 1024) unit *= 1024
  const n = max / unit
  return (STEPS.find((s) => s >= n * 1.04) ?? 1024) * unit
}

/** The measurement nearest to a moment. */
export function nearest(points: Usage['points'], t: number): number {
  let best = 0
  points.forEach((p, i) => {
    if (Math.abs(p.t - t) < Math.abs(points[best].t - t)) best = i
  })
  return best
}

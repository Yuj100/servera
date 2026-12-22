export interface Reading {
  /** ms since 1970. */
  at: number
  value: number
}

/** What was measured within the window, in order, cut where nothing was measured for longer than usual. */
export function stretches(times: string[], values: number[], from: number, to: number): Reading[][] {
  const all = times.map((t, i) => ({ at: Date.parse(t), value: values[i] })).filter((r) => r.at >= from && r.at <= to && Number.isFinite(r.value))
  const steps = all.slice(1).map((r, i) => r.at - all[i].at)
  const usual = steps.length > 1 ? steps.toSorted((a, b) => a - b)[Math.floor((steps.length - 1) / 2)] : Infinity
  const out: Reading[][] = []
  all.forEach((r, i) => {
    if (i === 0 || steps[i - 1] > 2.5 * usual) out.push([r])
    else out[out.length - 1].push(r)
  })
  return out
}

/** Whether there is a line to see: what was measured in the last minutes of a day is a speck at its edge. */
export function hasShape(lines: Reading[][], from: number, to: number): boolean {
  const all = lines.flat()
  return all.length > 1 && all[all.length - 1].at - all[0].at >= (to - from) / 25
}

/** The reading nearest to a moment. */
export function nearest(all: Reading[], at: number): Reading | undefined {
  let best: Reading | undefined
  for (const r of all) if (!best || Math.abs(r.at - at) < Math.abs(best.at - at)) best = r
  return best
}

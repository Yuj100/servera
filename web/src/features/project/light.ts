/** How long the light of a deploy takes to go around once, in ms. */
export const LAP = 2800

const TAIL = 0.3

/**
 * A line cannot fade along its length, so the light is many: each shorter and further back than the one
 * below it, adding a little strength. Together they rise softly at the head and trail off behind it. The
 * line they are drawn on has the length 1.
 */
export const rays = (lines: number) =>
  Array.from({ length: lines }, (_, i) => {
    const strength = (i + 0.5) / lines
    const start = 0.014 * strength
    const length = TAIL * (1 - strength ** 0.6)
    return { dash: `0 ${start} ${length} ${1 - start - length}`, opacity: 0.96 / (lines - 0.96 * i) }
  })

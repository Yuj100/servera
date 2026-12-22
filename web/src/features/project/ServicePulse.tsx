import { useContext, useMemo } from 'react'
import { px } from '@/lib/format'
import type { UUID } from '@/lib/types'
import { PulseContext } from './pulse'

const W = 64
const H = 20

/**
 * The last hour of a service, as a line on its card, and what it does now. A service that did
 * nothing measurable shows nothing.
 */
export function ServicePulse({ id }: { id: UUID }) {
  const pulse = useContext(PulseContext).get(id)
  const path = useMemo(() => {
    if (!pulse) return null
    // Two minutes to a point: a line of 64 px cannot show sixty.
    const pairs: number[] = []
    for (let i = pulse.values.length % 2; i < pulse.values.length; i += 2) {
      const have = [pulse.values[i], pulse.values[i + 1]].filter((v): v is number => v !== null)
      pairs.push(have.length ? have.reduce((a, b) => a + b, 0) / have.length : 0)
    }
    if (pairs.length < 2) return null
    const peak = Math.max(...pairs) || 1
    const at = pairs.map((v, i) => [(i / (pairs.length - 1)) * (W - 3), H - 2 - (v / peak) * (H - 5)] as const)
    const line = at.map(([x, y], i) => `${i ? 'L' : 'M'}${px(x)} ${px(y)}`).join('')
    return { line, area: `${line}V${H}H0Z`, end: at[at.length - 1] }
  }, [pulse])
  if (!pulse || !path) return null
  const what = pulse.kind === 'requests' ? 'requests' : 'CPU'
  return (
    <span className="flex min-w-0 items-center gap-2 font-normal" title={`${pulse.now} ${what} now; the line is the last hour`}>
      <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} aria-hidden className="shrink-0 overflow-visible text-fg-subtle">
        <path d={path.area} fill="currentColor" opacity={0.1} />
        <path d={path.line} fill="none" stroke="currentColor" strokeWidth={1.25} strokeLinejoin="round" strokeLinecap="round" />
        <circle cx={path.end[0]} cy={path.end[1]} r={2} className="fill-fg" />
      </svg>
      <span className="text-caption text-fg-muted tabular-nums">{pulse.now}</span>
    </span>
  )
}

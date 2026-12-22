import { useContext, useMemo } from 'react'
import { px } from '@/lib/format'
import type { UUID } from '@/lib/types'
import { NODE_WIDTH } from './canvasLayout'
import { PulseContext } from './pulse'

const H = 16

/** The last hour of a service that answers requests, as a pale line along the foot of its card. */
export function ServicePulse({ id }: { id: UUID }) {
  const pulse = useContext(PulseContext).get(id)
  const path = useMemo(() => {
    if (!pulse) return null
    const v = pulse
    // Three minutes to a point: a shape to feel, not a chart to read.
    const smooth = v.map((_, i) => (v[Math.max(0, i - 1)] + v[i] + v[Math.min(v.length - 1, i + 1)]) / 3)
    const peak = Math.max(...smooth)
    const line = smooth.map((y, i) => `${i ? 'L' : 'M'}${px((i / (smooth.length - 1)) * NODE_WIDTH)} ${px(H - 1 - (y / peak) * (H - 3))}`).join('')
    return `${line}V${H}H0Z`
  }, [pulse])
  if (!path) return null
  return (
    <span aria-hidden className="map-pulse pointer-events-none absolute inset-0 overflow-hidden rounded-card">
      <svg viewBox={`0 0 ${NODE_WIDTH} ${H}`} preserveAspectRatio="none" className="absolute inset-x-0 bottom-0 h-4 w-full text-fg">
        <path d={path} fill="currentColor" opacity={0.07} />
      </svg>
    </span>
  )
}

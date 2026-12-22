import { useLayoutEffect, useRef, useState } from 'react'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { cn } from '@/lib/cn'
import type { Tone } from '@/lib/words'

const ink: Record<Tone, string> = { success: 'text-success', warning: 'text-warning', danger: 'text-danger', neutral: 'text-fg-subtle' }

/**
 * How a deployment is, in one sign (experience.md, "Ship"): the amber light that goes around its card on
 * the map goes around here; live, green runs on from the light's head until the ring is closed, and the
 * check is drawn; a failure stops where it was and turns red. `reach` is how far around it is, 0 to 1;
 * without one, busy has no end in sight.
 */
export function DeployRing({ tone, busy, reach }: { tone: Tone; busy: boolean; reach: number | null }) {
  // The check draws itself for whoever saw it happen, not each time an old deployment is opened.
  const [seen] = useState(busy)
  const light = busy && reach === null
  const lap = useRef<HTMLSpanElement>(null)
  const ring = useRef<SVGSVGElement>(null)
  const lit = useRef(light)
  useLayoutEffect(() => {
    const was = lit.current
    lit.current = light
    if (!was || light || !lap.current || !ring.current) return
    // The light rests where it is. Green goes on from there; a ring that stays open ends there.
    const turn = lap.current.getAnimations().find((a) => a instanceof CSSAnimation)
    turn?.pause()
    const head = turn?.effect?.getComputedTiming().progress ?? 0
    ring.current.style.rotate = `${(head - (reach === 1 ? 0 : (reach ?? 0))) * 360 - 90}deg`
  }, [light, reach])
  return (
    <span aria-hidden className={cn('relative block size-7', ink[tone])}>
      <svg ref={ring} viewBox="0 0 28 28" className="absolute inset-0 size-full -rotate-90" fill="none" strokeWidth="2">
        <circle cx="14" cy="14" r="13" className="stroke-border" />
        <circle
          cx="14"
          cy="14"
          r="13"
          stroke="currentColor"
          strokeLinecap="round"
          pathLength={1}
          strokeDasharray={`${reach ?? 0} 2`}
          className={cn('transition-[stroke-dasharray] duration-travel ease-out-soft', !reach && 'opacity-0')}
        />
      </svg>
      {seen && <span ref={lap} className={cn('deploy-dial absolute inset-0 transition-opacity duration-surface', !light && 'opacity-0')} />}
      {tone === 'success' && (
        <span className="absolute inset-0 flex items-center justify-center">
          {seen ? (
            <DrawnCheck className="size-4 [&_path]:[animation-delay:260ms]" />
          ) : (
            <svg viewBox="0 0 16 16" className="size-4" fill="none">
              <path d="M3.5 8.5l3 3 6-7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </span>
      )}
    </span>
  )
}

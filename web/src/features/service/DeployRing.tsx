import { useState } from 'react'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { cn } from '@/lib/cn'
import type { Tone } from '@/lib/words'
import { LAP, rays } from '../project/light'

const ink: Record<Tone, string> = { success: 'text-success', warning: 'text-warning', danger: 'text-danger', neutral: 'text-fg-subtle' }

const light = rays(7)

/**
 * How a deployment is, in one sign (experience.md, "Ship"): the amber light that goes around its card on
 * the map goes around here; live closes the ring in green and draws the check; a failure stops where it
 * was and turns red. `reach` is how far around it is, 0 to 1; without one, busy has no end in sight.
 */
export function DeployRing({ tone, busy, reach }: { tone: Tone; busy: boolean; reach: number | null }) {
  // The check draws itself for whoever saw it happen, not each time an old deployment is opened.
  const [seen] = useState(busy)
  const travels = busy && reach === null
  return (
    <span aria-hidden className={cn('relative block size-7', ink[tone])}>
      <svg viewBox="0 0 28 28" className="absolute inset-0 size-full -rotate-90" fill="none" strokeWidth="2">
        <circle cx="14" cy="14" r="13" className="stroke-border" />
        <circle
          cx="14"
          cy="14"
          r="13"
          stroke="currentColor"
          strokeLinecap="round"
          pathLength={1}
          strokeDasharray={`${reach ?? 0} 2`}
          className={cn('transition-[stroke-dasharray] duration-travel ease-out-soft', travels && 'opacity-0')}
        />
        {travels && (
          // Drawn against the clock, so that the tail is behind the head.
          <g transform="matrix(1 0 0 -1 0 28)" stroke="currentColor" className="deploy-light motion-reduce:hidden" style={{ animationDuration: `${LAP}ms` }}>
            {light.map((l) => (
              <circle key={l.dash} cx="14" cy="14" r="13" pathLength={1} strokeDasharray={l.dash} opacity={l.opacity} />
            ))}
          </g>
        )}
      </svg>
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

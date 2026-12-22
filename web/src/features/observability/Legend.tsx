import { ChevronDown } from 'lucide-react'
import { MenuCheckItem, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import { COLORS } from './chart'
import type { Clock } from './clock'
import { Key } from './TimeChart'

const item = 'flex h-8 min-w-0 items-center gap-2 rounded-full px-3 text-caption max-sm:gap-1.5 max-sm:px-2 font-medium transition-colors'

/**
 * The services in the page's charts, once for all of them. Pointing at one lights its lines and the
 * others step back; pressing it shows it alone, and the next ones with it. When there are many, those
 * that have a colour are named and a menu has them all.
 */
export function Legend({
  services,
  chosen,
  onChoose,
  slotOf,
  clock,
}: {
  services: Array<{ id: string; name: string }>
  chosen: string[]
  onChoose: (ids: string[]) => void
  slotOf: (id: string) => number
  clock: Clock
}) {
  const toggle = (id: string) => onChoose(chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id])
  const many = services.length > COLORS + 1
  const shown = many ? services.filter((s) => slotOf(s.id) < COLORS || chosen.includes(s.id)) : services
  const light = (id: string | null) => clock.point({ line: id })
  return (
    <ul aria-label="Services" className="-ml-2 flex min-w-0 flex-wrap items-center gap-0.5 max-sm:-ml-1">
      {shown.map((s) => {
        const on = chosen.includes(s.id)
        return (
          <li key={s.id} className="min-w-0">
            <button
              type="button"
              aria-pressed={on}
              onClick={() => toggle(s.id)}
              onPointerEnter={(e) => e.pointerType === 'mouse' && light(s.id)}
              onPointerLeave={() => light(null)}
              onFocus={(e) => e.currentTarget.matches(':focus-visible') && light(s.id)}
              onBlur={() => light(null)}
              className={cn(item, on ? 'bg-surface-2 text-fg' : 'text-fg-muted hover:text-fg')}
            >
              <Key slot={slotOf(s.id)} className={cn('transition-opacity', chosen.length > 0 && !on && 'opacity-30')} />
              <span className="max-w-48 truncate">{s.name}</span>
            </button>
          </li>
        )
      })}
      {many && (
        <li>
          <MenuRoot>
            <MenuTrigger className={cn(item, 'gap-1 text-fg-muted hover:text-fg data-[state=open]:text-fg')}>
              {services.length - shown.length} More
              <ChevronDown aria-hidden className="size-4" />
            </MenuTrigger>
            <MenuContent align="start" className="max-h-96 overflow-y-auto">
              {services.map((s) => (
                <MenuCheckItem key={s.id} checked={chosen.includes(s.id)} onChange={() => toggle(s.id)}>
                  {s.name}
                </MenuCheckItem>
              ))}
            </MenuContent>
          </MenuRoot>
        </li>
      )}
    </ul>
  )
}

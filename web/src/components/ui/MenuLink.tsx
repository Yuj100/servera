import * as DM from '@radix-ui/react-dropdown-menu'
import { useRouter } from '@tanstack/react-router'
import { Check } from 'lucide-react'
import type { MouseEvent, ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { swallowSecond } from '@/lib/secondClick'
import { menuRow } from './Menu'

/** An item of a menu that leads to a page of its own. */
export function MenuLink({ href, newTab, icon, children }: { href: string; newTab?: boolean; icon?: ReactNode; children: ReactNode }) {
  const router = useRouter()
  // It is followed out here because the item closes the menu only while nothing has prevented its click.
  // A modifier opens it beside this page, as it does with any link.
  const follow = (e: MouseEvent) => {
    if (newTab || e.metaKey || e.ctrlKey || e.shiftKey) return
    e.preventDefault()
    void router.navigate({ href })
  }
  return (
    <div role="presentation" onClick={follow}>
      <DM.Item asChild onSelect={swallowSecond}>
        <a href={href} {...(newTab && { target: '_blank', rel: 'noreferrer' })} className={cn(menuRow, 'text-fg data-[highlighted]:bg-surface-3')}>
          {icon && <span className="shrink-0 text-fg-muted [&>svg]:size-4">{icon}</span>}
          {children}
        </a>
      </DM.Item>
    </div>
  )
}

/** At the end of the row of what is open or chosen. */
export const MenuCheck = () => <Check aria-label="Current" className="ml-auto size-4 shrink-0 text-fg-muted" />

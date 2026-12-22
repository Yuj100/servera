import { Ellipsis } from 'lucide-react'
import type { ReactNode } from 'react'
import type { Tone } from '@/components/Pane'
import { StateLine } from '@/components/StateLine'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'

export interface Says {
  /** The state's dot, or the check of something that just ended well. */
  mark: Tone | 'done'
  /** It goes on now. */
  busy?: boolean
  title: string
  aside?: ReactNode
  /** The one sentence it takes, where it takes one. */
  why?: ReactNode
}

/** Where the installation stands, and the one thing to do about it. On a phone the button comes after the words. */
export function Head({ says: s, action, menu }: { says: Says; action?: ReactNode; menu?: ReactNode }) {
  return (
    <header className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
      <StateLine as="h2" {...(s.mark === 'done' ? { mark: <DrawnCheck className="-mx-1 size-5 text-success" /> } : { tone: s.mark })} busy={s.busy} aside={s.aside} className="pr-2 sm:pr-4">
        <span key={s.title} role="status" className="animate-label-in">
          {s.title}
        </span>
      </StateLine>
      {action && <div className="col-span-full row-start-3 mt-5 pl-[26px] sm:col-span-1 sm:col-start-2 sm:row-start-1 sm:mt-0 sm:pl-0">{action}</div>}
      {menu && (
        <MenuRoot>
          <MenuTrigger asChild>
            <IconButton label="More" tooltip={false} className="col-start-2 row-start-1 bg-surface-2 hover:bg-surface-3 sm:col-start-3">
              <Ellipsis className="size-[18px]" />
            </IconButton>
          </MenuTrigger>
          <MenuContent>{menu}</MenuContent>
        </MenuRoot>
      )}
      {s.why && <p className={cn('col-span-full row-start-2 mt-1.5 pl-[26px] text-body leading-relaxed break-words', s.mark === 'danger' ? 'text-danger' : 'text-fg-muted')}>{s.why}</p>}
    </header>
  )
}

/** The page on its way: its first line, and the one row under it. */
export const Waiting = () => (
  <div role="status" aria-label="Loading" className="flex animate-appear flex-col gap-10">
    <div className="flex h-9 items-center gap-3.5">
      <Skeleton className="size-3 rounded-full" />
      <Skeleton className="h-5 w-52" />
    </div>
    <div className="pane flex h-[52px] items-center px-5">
      <Skeleton className="h-3 w-40" />
    </div>
  </div>
)

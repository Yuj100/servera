import { Ellipsis } from 'lucide-react'
import type { ReactNode } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'

/** What stands above lines: what is shown, the search, and at the end the span and everything else. */
export function Toolbar({ lead, search, children }: { lead?: ReactNode; search: ReactNode; children?: ReactNode }) {
  return (
    <div className="relative flex min-h-15 shrink-0 flex-wrap items-center gap-2 px-5 max-sm:pt-3">
      {lead && <div className="flex max-sm:basis-full">{lead}</div>}
      {/* On a phone the search has all of the row while someone writes, and never less than it can be read in. */}
      <div className="h-9 min-w-36 flex-1">
        <div className="max-w-[560px] max-sm:focus-within:absolute max-sm:focus-within:inset-x-5 max-sm:focus-within:z-20">{search}</div>
      </div>
      {children}
    </div>
  )
}

/** The rest of what can be done with the lines. */
export function More({ children }: { children: ReactNode }) {
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent>{children}</MenuContent>
    </MenuRoot>
  )
}

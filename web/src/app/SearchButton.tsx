import { Search } from 'lucide-react'
import { Kbd } from '@/components/ui/Kbd'
import { cn } from '@/lib/cn'
import { isMac } from '@/lib/platform'
import { useWindowActions } from './windowActions'

/** The way into Search in both bars: a field where there is room for one, its icon where there is not. */
export function SearchButton({ className }: { className?: string }) {
  const { search } = useWindowActions()
  return (
    <button
      type="button"
      aria-label="Search projects, services and settings"
      aria-keyshortcuts="Meta+K Control+K"
      onClick={search}
      className={cn(
        'flex size-9 shrink-0 items-center justify-center gap-2 rounded-control text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg sm:size-8',
        'md:h-8 md:w-44 md:justify-start md:bg-surface-2/70 md:pr-1.5 md:pl-2.5 md:text-body md:text-fg-subtle md:shadow-[inset_0_0_0_1px_var(--border)] md:hover:text-fg-muted lg:w-56',
        className,
      )}
    >
      <Search className="size-[18px] shrink-0 stroke-[1.75] md:size-4" />
      <span className="hidden flex-1 text-left md:inline">Search</span>
      <span className="hidden items-center gap-0.5 md:pointer-fine:flex">
        <Kbd>{isMac ? '⌘' : 'Ctrl'}</Kbd>
        <Kbd>K</Kbd>
      </span>
    </button>
  )
}

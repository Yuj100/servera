import { Link } from '@tanstack/react-router'
import { ChevronDown, ChevronLeft, Plus, Search } from 'lucide-react'
import { useEffect, type ReactNode } from 'react'
import { useCurrentShown } from '@/components/ui/useCurrentShown'
import { useMarker } from '@/components/ui/useMarker'
import { useMayAdd } from '@/features/add/useMayAdd'
import { useAway } from '@/lib/answers'
import { cn } from '@/lib/cn'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { useNearestWay } from '@/lib/wayBack'
import { AccountMenu } from './AccountMenu'
import { backLink } from './barStyles'
import { Logo } from './Logo'
import { StateControl } from './StateControl'
import { useRoom } from './useRoom'
import { useWindowActions } from './windowActions'

/**
 * The one bar of the window (experience.md, "One frame"), the same at every distance: where you are
 * on the left, the places of what is open in the middle, and on the right what is always at hand.
 * It has no ground of its own: what scrolls or lies under it fades out as it nears the bar.
 */
export function Bar({
  path,
  back,
  roomy = 'md',
  places,
  label,
  projectId,
}: {
  /** The names after the mark, the last of them a menu. */
  path?: ReactNode
  /** Where there is no room for the whole path, the way back to what this is in, in the mark's place. */
  back?: ReactNode
  /** The width from which the path has room. */
  roomy?: 'md' | 'lg'
  /** None while it is not known yet what is open: then their room stays empty. */
  places?: ReactNode
  /** What the places are of: "Storefront". */
  label: string
  projectId?: string
}) {
  const row = useRoom<HTMLDivElement>()
  const { search, add } = useWindowActions()
  const mayAdd = useMayAdd(projectId)
  const away = useAway()
  // What lies over the page goes back first.
  const nearest = useNearestWay()
  const small = roomy === 'lg' ? 'lg:hidden' : 'md:hidden'
  return (
    <>
      {/* The places stand in the middle as long as the names before them are whole; below 1024 px there is never the room. */}
      <header className="pointer-events-none absolute inset-x-0 top-0 z-30 [view-transition-name:bar]">
        <div aria-hidden className="absolute inset-x-0 top-0 -z-10 h-20 bg-linear-to-b from-bg from-65% to-transparent" />
        <div ref={row} className="flex h-14 items-center gap-1 px-3 *:pointer-events-auto sm:px-4 lg:grid lg:grid-cols-[1fr_auto_1fr] lg:gap-3">
          <div className="flex min-w-0 flex-1 items-center lg:max-w-(--room) lg:min-w-auto">
            {nearest ? (
              <button type="button" aria-label="Back" data-way={roomy} onClick={nearest} className={cn(backLink, small)}>
                <ChevronLeft />
              </button>
            ) : (
              back
            )}
            <Link
              to="/"
              aria-label="All projects"
              className={cn('touch flex size-9 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-surface-2', (!!back || !!nearest) && (roomy === 'lg' ? 'max-lg:hidden' : 'max-md:hidden'))}
            >
              <Logo withText={false} />
            </Link>
            {path}
          </div>
          <Places label={label} className="hidden md:flex">
            {places}
          </Places>
          <div className="flex shrink-0 items-center justify-end gap-0.5 lg:justify-self-end">
            {/* While nobody answers nothing can be added and little be found, and on a phone the words that say so need the room. */}
            <button type="button" onClick={search} aria-label="Search" title="Search (⌘K)" aria-keyshortcuts="Meta+K Control+K" className={cn(barButton, away && 'max-[359px]:hidden')}>
              <Search />
            </button>
            {mayAdd && (
              <button type="button" onClick={add} aria-label="Add" title="Add (⇧⌘K)" aria-keyshortcuts="Meta+Shift+K Control+Shift+K" className={cn(barButton, away && 'max-sm:hidden')}>
                <Plus />
              </button>
            )}
            <StateControl projectId={projectId} />
            <AccountMenu projectId={projectId} />
          </div>
        </div>
      </header>
      {/* On a phone the places stand where the thumb is. */}
      {places && (
        <div className="at-foot pointer-events-none absolute inset-x-0 bottom-3 z-30 flex justify-center px-2 md:hidden">
          <div className="pointer-events-auto max-w-full rounded-full bg-material px-1 py-0.5 shadow-float backdrop-blur-xl backdrop-saturate-150">
            <Places label={label} className="overflow-x-auto rounded-full px-px fade-more [scrollbar-width:none]">
              {places}
            </Places>
          </div>
        </div>
      )}
    </>
  )
}

const barButton =
  'touch inline-flex size-9 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg [&>svg]:size-[18px] [&>svg]:stroke-[1.75]'

/** The places of what is open, as words; the soft ground under the current one travels to the next. */
function Places({ children, label, className }: { children: ReactNode; label: string; className?: string }) {
  const row = useMarker<HTMLElement>()
  useCurrentShown(row)
  // 1 to 9 go to a place, in the order they stand.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const n = Number(e.key)
      if (!n || e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target) || overlayOpen()) return
      if (!row.current?.offsetParent) return
      row.current.querySelectorAll<HTMLAnchorElement>('a')[n - 1]?.click()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [row])
  return (
    <nav ref={row} aria-label={label} className={cn('relative isolate flex items-center', className)}>
      <span data-marker aria-hidden className="absolute inset-y-0.5 left-0 -z-10 rounded-full bg-surface-2 duration-panel ease-out-soft max-md:inset-y-1 max-md:bg-surface-3" />
      {children}
    </nav>
  )
}

/** Between two names of the path. */
export const PathStep = () => (
  <span aria-hidden className="mx-0.5 shrink-0 text-lead text-fg-subtle/60 select-none sm:mx-1">
    /
  </span>
)

/** Says that pressing a name opens something. */
export const PathChevron = () => <ChevronDown className="size-3.5 shrink-0 text-fg-subtle" aria-hidden />

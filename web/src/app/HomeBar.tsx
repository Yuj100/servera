import { Link, useRouterState } from '@tanstack/react-router'
import { UnderlineTabs, underlineTab } from '@/components/ui/Tabs'
import { useIsAdmin } from '@/lib/queries'
import { AccountMenu } from './AccountMenu'
import { Logo } from './Logo'
import { SearchButton } from './SearchButton'
import { StateControl } from './StateControl'
import { usePageTitle } from './usePageTitle'
import { WorkspaceSwitcher } from './WorkspaceSwitcher'

/**
 * The bar of every page outside a project (experience.md, "The places"): where you are at the left,
 * search, how things are and the account at the right, and the three places under it.
 */
export function HomeBar() {
  const isAdmin = useIsAdmin()
  const path = useRouterState({ select: (s) => s.location.pathname })
  // Adding a project belongs to Projects, whatever its address.
  const place = path.startsWith('/servers') ? 'servers' : path.startsWith('/settings') ? 'settings' : 'projects'
  usePageTitle({ projects: 'Projects', servers: 'Servers', settings: 'Settings' }[place])
  return (
    <div className="sticky top-0 z-30 shrink-0 border-b border-border bg-bg-subtle/85 backdrop-blur-xl backdrop-saturate-150">
      <div className="mx-auto max-w-[1240px] px-4 sm:px-8 lg:px-10">
        <div className="flex h-14 items-center gap-1">
          <Link to="/" aria-label="All projects" className="-ml-1.5 flex size-9 shrink-0 items-center justify-center rounded-control hover:bg-surface-2">
            <Logo withText={false} />
          </Link>
          <span aria-hidden className="mx-1 h-5 w-px shrink-0 bg-border-strong sm:mx-2" />
          <div className="min-w-0">
            <WorkspaceSwitcher />
          </div>
          <div className="ml-auto flex shrink-0 items-center gap-1 sm:gap-1.5">
            <SearchButton />
            <StateControl />
            <AccountMenu side="bottom" className="-mr-1" />
          </div>
        </div>
        <UnderlineTabs label="Places" className="-mb-px">
          <Link to="/" className={underlineTab} aria-current={place === 'projects' ? 'page' : undefined}>
            Projects
          </Link>
          {/* Servers are the installation's: its administrator's place (ADR 0042). */}
          {isAdmin && (
            <Link to="/servers" className={underlineTab} aria-current={place === 'servers' ? 'page' : undefined}>
              Servers
            </Link>
          )}
          <Link to="/settings/$pane" params={{ pane: 'you' }} className={underlineTab} aria-current={place === 'settings' ? 'page' : undefined}>
            Settings
          </Link>
        </UnderlineTabs>
      </div>
    </div>
  )
}

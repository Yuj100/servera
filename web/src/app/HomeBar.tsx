import { Link, useRouterState } from '@tanstack/react-router'
import { useIsAdmin } from '@/lib/queries'
import { Bar } from './Bar'
import { placeLink } from './barStyles'
import { usePageTitle } from './usePageTitle'
import { WorkspaceSwitcher } from './WorkspaceSwitcher'

const TITLES = { projects: 'Projects', servers: 'Servers', settings: 'Settings' }
/** Pages of a place that have a name of their own. */
const PAGES: Record<string, string> = { '/import/compose': 'Compose File', '/import/railway': 'Move from Railway' }

/** The bar outside a project: everything you have, the servers it runs on, and Settings. */
export function HomeBar() {
  const isAdmin = useIsAdmin()
  const path = useRouterState({ select: (s) => s.location.pathname })
  // Adding a project belongs to Projects, whatever its address.
  const place = path.startsWith('/servers') ? 'servers' : path.startsWith('/settings') ? 'settings' : 'projects'
  usePageTitle(PAGES[path] ?? TITLES[place])
  return (
    <Bar
      level="home"
      label="Servera"
      path={<WorkspaceSwitcher />}
      places={
        <>
          <Link to="/" {...placeLink(place === 'projects')}>
            Projects
          </Link>
          {/* Servers are the installation's: its administrator's place (ADR 0042). */}
          {isAdmin && (
            <Link to="/servers" {...placeLink(place === 'servers')}>
              Servers
            </Link>
          )}
          <Link to="/settings/$pane" params={{ pane: 'you' }} {...placeLink(place === 'settings')}>
            Settings
          </Link>
        </>
      }
    />
  )
}

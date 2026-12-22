import { Link } from '@tanstack/react-router'
import { Archive, ArrowUpCircle, Bell, ChevronLeft, ChevronRight, GitBranch, Globe, UserRound, Users } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'
import { settingsRoute } from '@/app/router'
import { backLink, linkRowClass, PageHeader } from '@/components/Pane'
import { EmptyState } from '@/components/ui/EmptyState'
import { AgentsPage } from '@/features/agents/AgentsPage'
import { cn } from '@/lib/cn'
import type { SettingsPane } from '@/lib/places'
import { useIsAdmin } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { AccountSection } from './AccountSection'
import { ApiTokensSection } from './ApiTokensSection'
import { AuditLogSection } from './AuditLogSection'
import { BackupsPane } from './backups/BackupsPane'
import { CloudflareSection } from './CloudflareSection'
import { DomainsSection } from './DomainsSection'
import { GitHubSection } from './GitHubSection'
import { MembersSection } from './MembersSection'
import { NotificationsSection } from './NotificationsSection'
import { RegistriesSection } from './RegistriesSection'
import { SignInSection } from './SignInSection'
import { UpdatesSection } from './UpdatesSection'
import { WorkspaceSection } from './WorkspaceSection'

interface PaneInfo {
  title: string
  icon?: ReactNode
  /** The pane it is a page of; without one it is in the side list. */
  under?: SettingsPane
}

const PANES: Record<SettingsPane, PaneInfo> = {
  you: { title: 'You', icon: <UserRound /> },
  tokens: { title: 'API Tokens', under: 'you' },
  agents: { title: 'Agents', under: 'you' },
  notifications: { title: 'Notifications', icon: <Bell /> },
  backups: { title: 'Backups', icon: <Archive /> },
  domains: { title: 'Domains', icon: <Globe /> },
  sources: { title: 'Sources', icon: <GitBranch /> },
  people: { title: 'People', icon: <Users /> },
  'sign-in': { title: 'Sign-In', under: 'people' },
  activity: { title: 'Activity Log', under: 'people' },
  updates: { title: 'Updates', icon: <ArrowUpCircle /> },
}

/** The panes a person can use: the installation's are its administrator's (ADR 0042). */
function useVisiblePanes(): SettingsPane[] {
  const isAdmin = useIsAdmin()
  const { current } = useWorkspace()
  const manages = current?.role === 'owner' || current?.role === 'admin'
  const deploys = !!current && current.role !== 'viewer'
  const can: Record<SettingsPane, boolean> = {
    you: true,
    tokens: true,
    agents: true,
    notifications: isAdmin,
    backups: isAdmin,
    domains: isAdmin,
    sources: isAdmin || deploys,
    people: !!current,
    'sign-in': isAdmin,
    activity: manages,
    updates: isAdmin,
  }
  return (Object.keys(PANES) as SettingsPane[]).filter((p) => can[p])
}

/** Settings (experience.md, "Settings"): seven panes in a side list, and the one that is open. */
export function SettingsPage() {
  const { pane } = settingsRoute.useParams() as { pane: SettingsPane }
  const visible = useVisiblePanes()
  const info = PANES[pane]
  const listed = visible.filter((p) => !PANES[p].under)
  const current = info.under ?? pane

  return (
    // The gutter is reserved even when a pane fits, so switching to a long one does not narrow the
    // page by a scrollbar's width and shift it sideways.
    <div className="h-full overflow-y-auto scrollbar-gutter-stable">
      <div className="mx-auto grid max-w-[1240px] grid-cols-1 gap-6 px-4 pt-4 pb-24 sm:px-8 sm:pt-8 md:grid-cols-[190px_minmax(0,1fr)] md:gap-10 lg:grid-cols-[210px_minmax(0,1fr)] lg:gap-14 lg:px-10">
        <h1 className="sr-only">Settings</h1>
        <PaneStrip panes={listed} current={current} />
        <nav aria-label="Settings" className="sticky top-8 hidden self-start md:block">
          <ul className="flex flex-col gap-0.5">
            {listed.map((p) => (
              <li key={p}>
                <Link
                  to="/settings/$pane"
                  params={{ pane: p }}
                  aria-current={p === current ? 'page' : undefined}
                  className={cn(
                    'flex h-9 items-center gap-2.5 rounded-control px-2.5 text-lead transition-colors [&_svg]:size-[18px] [&_svg]:stroke-[1.75]',
                    p === current ? 'bg-surface-3 font-medium text-fg' : 'text-fg-muted hover:bg-surface-2 hover:text-fg',
                  )}
                >
                  {PANES[p].icon}
                  {PANES[p].title}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
        <div key={pane} className="max-w-[780px] min-w-0 animate-appear">
          {visible.includes(pane) ? (
            <>
              <PageHeader
                level={2}
                title={info.title}
                back={
                  info.under && (
                    <Link to="/settings/$pane" params={{ pane: info.under }} className={backLink}>
                      <ChevronLeft />
                      {PANES[info.under].title}
                    </Link>
                  )
                }
              />
              <PaneBody pane={pane} visible={visible} />
            </>
          ) : (
            <EmptyState title={`${info.title} is for administrators`} description="Ask an administrator of this Servera to change it." />
          )}
        </div>
      </div>
    </div>
  )
}

function PaneBody({ pane, visible }: { pane: SettingsPane; visible: SettingsPane[] }) {
  const { current: workspace } = useWorkspace()
  const isAdmin = useIsAdmin()
  const pages = visible.filter((p) => PANES[p].under === pane)
  const more = pages.length > 0 && (
    <ul className="divide-y divide-border border-t border-border">
      {pages.map((p) => (
        <li key={p}>
          <Link to="/settings/$pane" params={{ pane: p }} className={linkRowClass}>
            <span className="min-w-0 flex-1 text-lead font-medium">{PANES[p].title}</span>
            <ChevronRight />
          </Link>
        </li>
      ))}
    </ul>
  )
  switch (pane) {
    case 'you':
      return (
        <div className="flex flex-col gap-10">
          <AccountSection />
          {more}
        </div>
      )
    case 'tokens':
      return <ApiTokensSection />
    case 'agents':
      return <AgentsPage />
    case 'notifications':
      return <NotificationsSection />
    case 'backups':
      return <BackupsPane />
    case 'domains':
      return (
        <div className="flex flex-col gap-10">
          <DomainsSection />
          <CloudflareSection />
        </div>
      )
    case 'sources':
      return (
        <div className="flex flex-col gap-10">
          {isAdmin && <GitHubSection />}
          {workspace && workspace.role !== 'viewer' && <RegistriesSection key={workspace.id} workspace={workspace} />}
        </div>
      )
    case 'people':
      return (
        workspace && (
          <div key={workspace.id} className="flex flex-col gap-10">
            <MembersSection workspace={workspace} />
            {(workspace.role === 'owner' || workspace.role === 'admin') && <WorkspaceSection workspace={workspace} />}
            {more}
          </div>
        )
      )
    case 'sign-in':
      return <SignInSection />
    case 'activity':
      return workspace && <AuditLogSection key={workspace.id} workspace={workspace} />
    case 'updates':
      return <UpdatesSection />
  }
}

/**
 * Below a tablet's width the side list becomes one row of the panes that scrolls sideways, the
 * current one in view (ADR 0049): a phone keeps the whole width for the pane itself.
 */
function PaneStrip({ panes, current }: { panes: SettingsPane[]; current: SettingsPane }) {
  const row = useRef<HTMLDivElement>(null)
  useEffect(() => {
    row.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest', inline: 'center' })
  }, [current])
  return (
    <nav aria-label="Settings" className="sticky top-0 z-10 -mx-4 -mt-4 bg-bg/90 py-2 backdrop-blur-xl sm:-mx-8 sm:-mt-8 md:hidden">
      <div ref={row} className="flex gap-1.5 overflow-x-auto px-4 [scrollbar-width:none] sm:px-8">
        {panes.map((p) => (
          <Link key={p} to="/settings/$pane" params={{ pane: p }} aria-current={p === current ? 'page' : undefined} className={paneChip(p === current)}>
            {PANES[p].icon}
            {PANES[p].title}
          </Link>
        ))}
      </div>
    </nav>
  )
}

/** One pane in the row a phone shows. */
const paneChip = (on: boolean) =>
  cn(
    'flex h-9 shrink-0 items-center gap-2 rounded-full px-3.5 text-body whitespace-nowrap transition-colors [&_svg]:size-4 [&_svg]:stroke-[1.75]',
    on ? 'bg-fg font-medium text-bg' : 'bg-surface-2 text-fg-muted',
  )

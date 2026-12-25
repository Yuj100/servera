import { useNavigate, type LinkProps } from '@tanstack/react-router'
import { useEffect } from 'react'
import { settingsRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { BackHeader, Groups, SettingsFrame } from '@/components/Pane'
import { EmptyState } from '@/components/ui/EmptyState'
import { AgentsPage } from '@/features/agents/AgentsPage'
import { SETTINGS_NAMES, SETTINGS_PANES, type SettingsPane } from '@/lib/places'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { useIsAdmin } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { AccountSection } from './AccountSection'
import { AdministratorsSection } from './AdministratorsSection'
import { AuditLogSection } from './AuditLogSection'
import { BackupsPane } from './backups/BackupsPane'
import { DomainsSection } from './DomainsSection'
import { MembersSection } from './MembersSection'
import { NotificationsSection } from './NotificationsSection'
import { SignInSection } from './SignInSection'
import { SourcesSection } from './SourcesSection'
import { UpdatesSection } from './UpdatesSection'
import { WorkspaceSection } from './WorkspaceSection'

/** The panes that are pages of another; the others are in the side list. */
const UNDER: Partial<Record<SettingsPane, SettingsPane>> = { agents: 'you', administrators: 'people', 'sign-in': 'people', activity: 'people' }

/** The panes a person can use: the installation's are its administrator's (ADR 0042). */
function useVisiblePanes(): SettingsPane[] {
  const isAdmin = useIsAdmin()
  const { current } = useWorkspace()
  const manages = current?.role === 'owner' || current?.role === 'admin'
  const deploys = !!current && current.role !== 'viewer'
  const can: Record<SettingsPane, boolean> = {
    you: true,
    agents: true,
    notifications: isAdmin,
    backups: isAdmin,
    domains: isAdmin,
    sources: isAdmin || deploys,
    people: !!current,
    administrators: isAdmin,
    'sign-in': isAdmin,
    activity: manages,
    updates: isAdmin,
  }
  return SETTINGS_PANES.filter((p) => can[p])
}

/** Settings (experience.md, "Settings"): the words of its panes, and the one that is open. */
export function SettingsPage() {
  const { pane } = settingsRoute.useParams() as { pane: SettingsPane }
  const navigate = useNavigate()
  const visible = useVisiblePanes()
  const title = SETTINGS_NAMES[pane]
  const under = UNDER[pane]
  useEffect(() => {
    if (!under) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !isTypingTarget(e.target) && !overlayOpen()) void navigate({ to: '/settings/$pane', params: { pane: under } })
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [under, navigate])
  const current = under ?? pane
  const items = visible
    .filter((p) => !UNDER[p])
    .map((p) => ({ id: p, label: SETTINGS_NAMES[p], to: { to: '/settings/$pane', params: { pane: p } } as LinkProps, current: p === current }))
  return (
    <SettingsFrame label="Settings" items={items} pane={pane}>
      {/* The header of a page that is under another is its heading. */}
      {(!under || !visible.includes(pane)) && <h1 className="sr-only">{title}</h1>}
      {!visible.includes(pane) ? (
        pane === 'people' ? (
          <EmptyState title="You are in no workspace" description="An invitation brings you into one." />
        ) : (
          // Sources are for everyone who deploys.
          <NotYours who={pane === 'sources' ? 'viewers' : 'administrators'} />
        )
      ) : (
        <>
          {/* The Activity Log brings its own: its filter is in it. */}
          {under && pane !== 'activity' && <BackHeader title={title} to={{ to: '/settings/$pane', params: { pane: under } }} />}
          <PaneBody pane={pane} />
        </>
      )}
    </SettingsFrame>
  )
}

function PaneBody({ pane }: { pane: SettingsPane }) {
  const { current: workspace } = useWorkspace()
  switch (pane) {
    case 'you':
      return <AccountSection />
    case 'agents':
      return <AgentsPage />
    case 'notifications':
      return <NotificationsSection />
    case 'backups':
      return <BackupsPane />
    case 'domains':
      return <DomainsSection />
    case 'sources':
      return <SourcesSection key={workspace?.id} />
    case 'people':
      return (
        workspace && (
          <Groups key={workspace.id}>
            <MembersSection workspace={workspace} />
            <WorkspaceSection workspace={workspace} />
          </Groups>
        )
      )
    case 'administrators':
      return <AdministratorsSection />
    case 'sign-in':
      return <SignInSection />
    case 'activity':
      return workspace && <AuditLogSection key={workspace.id} workspace={workspace} />
    case 'updates':
      return <UpdatesSection />
  }
}

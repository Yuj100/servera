import { settingsRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { BackHeader, Groups } from '@/components/Pane'
import { EmptyState } from '@/components/ui/EmptyState'
import { AgentsPage } from '@/features/agents/AgentsPage'
import { ExtensionsPane } from '@/features/extensions/ExtensionsPane'
import { SETTINGS_NAMES, type SettingsPane } from '@/lib/places'
import { useWorkspace } from '@/lib/workspace'
import { AccountSection } from './AccountSection'
import { AdministratorsSection } from './AdministratorsSection'
import { AuditLogSection } from './AuditLogSection'
import { BackupsPane } from './backups/BackupsPane'
import { DomainsSection } from './DomainsSection'
import { InstallationSettings } from './InstallationSettings'
import { MembersSection } from './MembersSection'
import { NotificationsSection } from './NotificationsSection'
import { UNDER, useEscapeTo, useVisiblePanes } from './panes'
import { SignInSection } from './SignInSection'
import { SourcesSection } from './SourcesSection'
import { UpdatesSection } from './UpdatesSection'
import { WorkspaceSection } from './WorkspaceSection'

/** Settings (experience.md, "Settings"): the words of its panes, and the one that is open. */
export function SettingsPage() {
  const { pane } = settingsRoute.useParams() as { pane: SettingsPane }
  const visible = useVisiblePanes()
  const title = SETTINGS_NAMES[pane]
  const under = UNDER[pane]
  useEscapeTo(under && { to: '/settings/$pane', params: { pane: under } })
  return (
    <InstallationSettings pane={pane}>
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
    </InstallationSettings>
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
    case 'extensions':
      return <ExtensionsPane />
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

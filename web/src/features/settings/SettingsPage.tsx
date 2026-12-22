import type { LinkProps } from '@tanstack/react-router'
import { settingsRoute } from '@/app/router'
import { BackHeader, Group, Row, SettingsFrame } from '@/components/Pane'
import { EmptyState } from '@/components/ui/EmptyState'
import { AgentsPage } from '@/features/agents/AgentsPage'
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
  /** The pane it is a page of; without one it is in the side list. */
  under?: SettingsPane
}

const PANES: Record<SettingsPane, PaneInfo> = {
  you: { title: 'You' },
  tokens: { title: 'API Tokens', under: 'you' },
  agents: { title: 'Agents', under: 'you' },
  notifications: { title: 'Notifications' },
  backups: { title: 'Backups' },
  domains: { title: 'Domains' },
  sources: { title: 'Sources' },
  people: { title: 'People' },
  'sign-in': { title: 'Sign-In', under: 'people' },
  activity: { title: 'Activity Log', under: 'people' },
  updates: { title: 'Updates' },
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

/** Settings (experience.md, "Settings"): the words of its panes, and the one that is open. */
export function SettingsPage() {
  const { pane } = settingsRoute.useParams() as { pane: SettingsPane }
  const visible = useVisiblePanes()
  const info = PANES[pane]
  const current = info.under ?? pane
  const items = visible
    .filter((p) => !PANES[p].under)
    .map((p) => ({ id: p, label: PANES[p].title, to: { to: '/settings/$pane', params: { pane: p } } as LinkProps, current: p === current }))
  return (
    <SettingsFrame label="Settings" items={items} pane={pane}>
      <h1 className="sr-only">{info.title}</h1>
      {!visible.includes(pane) ? (
        <EmptyState title={`${info.title} is for administrators`} description="Ask an administrator of this Servera to change it." />
      ) : (
        <>
          {info.under && <BackHeader title={info.title} to={{ to: '/settings/$pane', params: { pane: info.under } }} />}
          <PaneBody pane={pane} visible={visible} />
        </>
      )}
    </SettingsFrame>
  )
}

function PaneBody({ pane, visible }: { pane: SettingsPane; visible: SettingsPane[] }) {
  const { current: workspace } = useWorkspace()
  const isAdmin = useIsAdmin()
  const pages = visible.filter((p) => PANES[p].under === pane)
  const more = pages.length > 0 && (
    <Group>
      {pages.map((p) => (
        <Row key={p} title={PANES[p].title} to={{ to: '/settings/$pane', params: { pane: p } }} />
      ))}
    </Group>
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

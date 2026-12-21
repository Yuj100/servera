import { useQuery } from '@tanstack/react-query'
import { Archive, ArrowUpCircle, Bell, Cloud, GitBranch, Globe, KeyRound, LayoutGrid, LogIn, Package, ScrollText, ShieldAlert, UserRound, Users } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { PageHeader } from '@/components/Pane'
import { EmptyState } from '@/components/ui/EmptyState'
import { cn } from '@/lib/cn'
import { meQuery } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { BackupsPane } from './backups/BackupsPane'
import { DomainsSection } from './DomainsSection'
import { AccountSection } from './AccountSection'
import { ApiTokensSection } from './ApiTokensSection'
import { AuditLogSection } from './AuditLogSection'
import { CloudflareSection } from './CloudflareSection'
import { GitHubSection } from './GitHubSection'
import { SignInSection } from './SignInSection'
import { MembersSection } from './MembersSection'
import { NotificationsSection } from './NotificationsSection'
import { RegistriesSection } from './RegistriesSection'
import { UpdatesSection } from './UpdatesSection'
import { WorkspaceSection } from './WorkspaceSection'

type Pane = 'workspace' | 'members' | 'registries' | 'audit' | 'backups' | 'domains' | 'signin' | 'github' | 'cloudflare' | 'notifications' | 'updates' | 'account' | 'tokens'

interface PaneInfo {
  id: Pane
  title: string
  icon: ReactNode
  /** The page's own title, when it says more than the item in the list. */
  heading?: string
  /** One line under the title: what this pane is for (experience.md, "Settings"). */
  summary: string
  /** Whose settings: the current workspace's, the installation's (its administrator's) or yours. */
  group: 'workspace' | 'installation' | 'account'
}

const panes: PaneInfo[] = [
  {
    id: 'workspace',
    title: 'General',
    icon: <LayoutGrid />,
    heading: 'Workspace settings',
    summary: 'Changes here apply to everyone in this workspace.',
    group: 'workspace',
  },
  {
    id: 'members',
    title: 'Members',
    icon: <Users />,
    summary: 'Who is in this workspace, with which role, and who is invited.',
    group: 'workspace',
  },
  {
    id: 'registries',
    title: 'Registries',
    icon: <Package />,
    summary: 'Credentials for private container images, used whenever a service pulls one.',
    group: 'workspace',
  },
  {
    id: 'audit',
    title: 'Audit log',
    icon: <ScrollText />,
    summary: 'Every change made in this workspace, by whom and when.',
    group: 'workspace',
  },
  {
    id: 'backups',
    title: 'Backups',
    icon: <Archive />,
    summary: 'Copies of your databases, volumes and buckets that survive the loss of this server.',
    group: 'installation',
  },
  {
    id: 'domains',
    title: 'Domains',
    icon: <Globe />,
    summary: 'The dashboard’s address, and the domain apps get their names under.',
    group: 'installation',
  },
  {
    id: 'signin',
    title: 'Sign-in',
    icon: <LogIn />,
    summary: 'How people sign in: with a password, or through your identity provider.',
    group: 'installation',
  },
  {
    id: 'github',
    title: 'Git providers',
    icon: <GitBranch />,
    summary: 'Where private repositories are built from, and deployed on every push.',
    group: 'installation',
  },
  {
    id: 'cloudflare',
    title: 'Cloudflare',
    icon: <Cloud />,
    summary: 'Custom domains on Cloudflare, set up in one step that you confirm.',
    group: 'installation',
  },
  {
    id: 'notifications',
    title: 'Notifications',
    icon: <Bell />,
    summary: 'Where Servera tells you about failed deploys, offline servers and full disks.',
    group: 'installation',
  },
  {
    id: 'updates',
    title: 'Updates',
    icon: <ArrowUpCircle />,
    summary: 'The version this installation runs, and the releases after it.',
    group: 'installation',
  },
  {
    id: 'account',
    title: 'Profile & security',
    icon: <UserRound />,
    summary: 'Your name, how you sign in, and where you are signed in.',
    group: 'account',
  },
  {
    id: 'tokens',
    title: 'API Tokens',
    icon: <KeyRound />,
    summary: 'Tokens for the CLI, CI and AI agents, each limited to what it needs.',
    group: 'account',
  },
]

/**
 * Settings: a side list grouped by whose settings they are (the installation's, then yours), and
 * the selected pane as grouped forms. Each pane says what it controls in an (i), not a paragraph.
 */
export function SettingsPage() {
  const me = useQuery(meQuery)
  const isAdmin = me.data?.user.admin ?? false
  const { current: workspace } = useWorkspace()
  const manages = workspace?.role === 'owner' || workspace?.role === 'admin'
  // The workspace's General pane is its owners' and admins'; Members is everyone's in it; Registries
  // is for those who deploy (viewers do not).
  const deploys = !!workspace && workspace.role !== 'viewer'
  const visible = panes.filter((p) =>
    p.group === 'installation'
      ? isAdmin
      : p.id === 'workspace' || p.id === 'audit'
        ? manages
        : p.id === 'members'
          ? !!workspace
          : p.id === 'registries'
            ? deploys
            : true,
  )
  const fromHash = () => (window.location.hash.slice(1) as Pane) || visible[0]?.id || 'tokens'
  const [pane, setPane] = useState<Pane>(fromHash)
  useEffect(() => {
    const onHash = () => setPane(fromHash())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  })
  const current = visible.find((p) => p.id === pane) ?? visible[0]
  const groups: Array<[string, PaneInfo[]]> = [
    ['Workspace', visible.filter((p) => p.group === 'workspace')],
    ['Installation', visible.filter((p) => p.group === 'installation')],
    ['Your account', visible.filter((p) => p.group === 'account')],
  ]

  return (
    // The gutter is reserved even when a pane fits, so switching to a long pane (Backups, Account)
    // does not narrow the page by a scrollbar's width and shift it sideways.
    <div className="h-full overflow-y-auto scrollbar-gutter-stable">
      <div className="mx-auto grid max-w-[1240px] grid-cols-1 gap-6 px-4 pt-4 pb-24 sm:px-8 sm:pt-8 md:grid-cols-[190px_minmax(0,1fr)] md:gap-10 lg:grid-cols-[210px_minmax(0,1fr)] lg:gap-14 lg:px-10">
        <h1 className="sr-only">Settings</h1>
        <PaneStrip panes={visible} current={current?.id} />
        <nav aria-label="Settings" className="sticky top-8 hidden self-start md:block">
          {groups.map(([title, items]) =>
            items.length === 0 ? null : (
              <div key={title} className="mb-6">
                <h2 className="mb-1.5 px-2.5 text-micro font-semibold text-fg-subtle">{title}</h2>
                <ul className="flex flex-col gap-0.5">
                  {items.map((p) => {
                    const on = p.id === current?.id
                    return (
                      <li key={p.id}>
                        <a
                          href={`#${p.id}`}
                          aria-current={on ? 'page' : undefined}
                          className={cn(
                            'flex h-8 items-center gap-2.5 rounded-control px-2.5 text-body transition-colors [&_svg]:size-4 [&_svg]:stroke-[1.75]',
                            on ? 'bg-surface-2 font-medium text-fg [&_svg]:text-fg' : 'text-fg-muted hover:bg-surface-2/60 hover:text-fg [&_svg]:text-fg-subtle',
                          )}
                        >
                          {p.icon}
                          {p.title}
                        </a>
                      </li>
                    )
                  })}
                </ul>
              </div>
            ),
          )}
        </nav>
        <div className="min-w-0 max-w-[780px]">
          {current ? (
            <div key={current.id} className="animate-rise">
              <PageHeader level={2} title={current.heading ?? current.title} summary={current.summary} />
              <div>
                {current.id === 'workspace' && workspace && <WorkspaceSection key={workspace.id} workspace={workspace} />}
                {current.id === 'members' && workspace && <MembersSection key={workspace.id} workspace={workspace} />}
                {current.id === 'registries' && workspace && <RegistriesSection key={workspace.id} workspace={workspace} />}
                {current.id === 'audit' && workspace && <AuditLogSection key={workspace.id} workspace={workspace} />}
                {current.id === 'backups' && (
                  <BackupsPane />
                )}
                {current.id === 'domains' && <DomainsSection />}
                {current.id === 'signin' && <SignInSection />}
                {current.id === 'github' && <GitHubSection />}
                {current.id === 'cloudflare' && <CloudflareSection />}
                {current.id === 'notifications' && <NotificationsSection />}
                {current.id === 'updates' && <UpdatesSection />}
                {current.id === 'account' && <AccountSection />}
                {current.id === 'tokens' && <ApiTokensSection />}
              </div>
            </div>
          ) : (
            <EmptyState
              icon={<ShieldAlert />}
              title="Owners only"
              description="Ask an owner of this Servera installation to manage backups, GitHub and notifications."
            />
          )}
        </div>
      </div>
    </div>
  )
}

/**
 * Below a tablet's width the side list becomes one row of the panes that scrolls sideways, the
 * current one in view (ADR 0049): a phone keeps the whole width for the pane itself.
 */
function PaneStrip({ panes, current }: { panes: PaneInfo[]; current?: string }) {
  const row = useRef<HTMLDivElement>(null)
  useEffect(() => {
    row.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest', inline: 'center' })
  }, [current])
  return (
    <nav aria-label="Settings" className="sticky top-0 z-10 -mx-4 -mt-4 bg-bg/90 py-2 backdrop-blur-xl sm:-mx-8 sm:-mt-8 md:hidden">
      <div ref={row} className="flex gap-1.5 overflow-x-auto px-4 [scrollbar-width:none] sm:px-8">
        {panes.map((p) => {
          const on = p.id === current
          return (
            <a
              key={p.id}
              href={`#${p.id}`}
              aria-current={on ? 'page' : undefined}
              className={cn(
                'flex h-9 shrink-0 items-center gap-2 rounded-full px-3.5 text-body whitespace-nowrap transition-colors [&_svg]:size-4 [&_svg]:stroke-[1.75]',
                on ? 'bg-fg font-medium text-bg' : 'bg-surface-2 text-fg-muted',
              )}
            >
              {p.icon}
              {p.title}
            </a>
          )
        })}
      </div>
    </nav>
  )
}

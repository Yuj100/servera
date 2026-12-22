import * as RD from '@radix-ui/react-dialog'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { ArrowRight, Bot, CircleCheck, Download, FolderKanban, Plus, Search, Server, Settings, Trash2 } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { ProjectLogo } from '@/components/ProjectLogo'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Kbd } from '@/components/ui/Kbd'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { RecentlyDeletedDialog } from '@/features/deleted/RecentlyDeleted'
import { cn } from '@/lib/cn'
import { useDeleted } from '@/lib/deleted'
import { paletteFilter } from '@/lib/paletteFilter'
import { isMac } from '@/lib/platform'
import { meQuery, useIsAdmin, useNodes, useProjects, versionQuery } from '@/lib/queries'
import type { ProjectListItem, SourceConfig } from '@/lib/types'
import { AccountMenu } from './AppShell'
import { Logo } from './Logo'
import { WorkspaceSwitcher } from './WorkspaceSwitcher'

/**
 * The bar of every page outside a project (experience.md, "Information architecture"). Two rows,
 * as Apple separates them: a toolbar (scope, search, status, account) and a tab row for the three
 * places. It uses the project bar's vocabulary (logo | scope) and the inspector's underlined tabs.
 */
export function HomeBar({ onShortcuts, onNewProject, onImport }: { onShortcuts: () => void; onNewProject: () => void; onImport: () => void }) {
  const me = useQuery(meQuery)
  const isOwner = me.data?.user.admin ?? false
  const path = useRouterState({ select: (s) => s.location.pathname })
  const [searchOpen, setSearchOpen] = useState(false)
  const [deletedOpen, setDeletedOpen] = useState(false)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === 'k' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        setSearchOpen((o) => !o)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // A newer release marks Settings with a dot, as a status: no count, nothing red (ADR 0021).
  const version = useQuery({ ...versionQuery, enabled: isOwner })
  const update = version.data?.updateAvailable ? version.data.latest?.version : undefined
  const tabs: Array<{ to: '/' | '/nodes' | '/agents' | '/settings'; label: string; active: boolean; hash?: string; note?: string; ai?: boolean }> = [
    { to: '/', label: 'Projects', active: path === '/' },
    // Servers are the installation's: its administrator's place (ADR 0042).
    ...(isOwner ? [{ to: '/nodes' as const, label: 'Servers', active: path.startsWith('/nodes') }] : []),
    { to: '/agents', label: 'Agents', active: path.startsWith('/agents'), ai: true },
    // Everyone has account settings (ADR 0043); the installation's panes are the administrator's.
    { to: '/settings', label: 'Settings', active: path.startsWith('/settings'), hash: update ? 'updates' : undefined, note: update ? `Servera ${update} is available` : undefined },
  ]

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

          <div className="ml-auto flex shrink-0 items-center gap-1 sm:gap-2">
            <button
              type="button"
              aria-label="Search projects and services"
              aria-keyshortcuts="Meta+K Control+K"
              onClick={() => setSearchOpen(true)}
              className="flex size-9 items-center justify-center gap-2 rounded-control text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg sm:h-8 sm:w-48 sm:justify-start sm:bg-surface-2/70 sm:pr-1.5 sm:pl-3 sm:text-body sm:text-fg-subtle sm:shadow-[inset_0_0_0_1px_var(--border)] sm:hover:text-fg-muted lg:w-60"
            >
              <Search className="size-[18px] sm:size-3.5" />
              <span className="hidden flex-1 text-left sm:inline">Search</span>
              <span className="hidden items-center pointer-fine:flex">
                <Kbd>{isMac ? '⌘' : 'Ctrl'}</Kbd>
                <Kbd className="ml-0.5">K</Kbd>
              </span>
            </button>
            <HealthButton />
            <AccountMenu onShortcuts={onShortcuts} compact side="bottom" />
          </div>
        </div>
        <nav aria-label="Places" className="-mb-px flex items-end gap-5 overflow-x-auto [scrollbar-width:none] sm:gap-6">
          {tabs.map((t) => (
            <Link
              key={t.to}
              to={t.to}
              hash={t.hash}
              title={t.note}
              aria-current={t.active ? 'page' : undefined}
              className={cn(
                'relative flex h-11 shrink-0 items-center text-lead font-medium transition-colors',
                'after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:rounded-full after:transition-colors',
                t.active ? 'text-fg after:bg-fg' : 'text-fg-muted after:bg-transparent hover:text-fg',
              )}
            >
              {t.label}
              {t.ai && (
                <span aria-hidden className="ai-dot ml-2 size-1.5 rounded-full" />
              )}
              {t.note && (
                <>
                  <span aria-hidden className="ml-1.5 size-1.5 rounded-full bg-change" />
                  <span className="sr-only">: {t.note}</span>
                </>
              )}
            </Link>
          ))}
        </nav>
      </div>
      <GlobalSearch open={searchOpen} onOpenChange={setSearchOpen} onNewProject={onNewProject} onImport={onImport} onDeleted={() => setDeletedOpen(true)} />
      <RecentlyDeletedDialog open={deletedOpen} onOpenChange={setDeletedOpen} />
    </div>
  )
}

// ---- status -------------------------------------------------------------------------------------

/**
 * One status for the whole installation, as a status page shows it: a dot and a word when all is
 * well, the number of issues when not, and the issues themselves (with links) on click.
 */
function HealthButton() {
  const projects = useProjects()
  const nodes = useNodes(30_000)
  const failing = (projects.data ?? []).filter((p) => p.failing > 0)
  const offline = (nodes.data ?? []).filter((n) => !n.online)
  const issues = failing.length + offline.length
  const loading = projects.isPending || nodes.isPending
  return (
    <PopoverRoot>
      <PopoverTrigger
        className="flex h-9 items-center gap-2 rounded-full px-3 text-body font-medium text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg sm:h-8"
        aria-label={issues ? `${issues} issues` : 'Status: operational'}
      >
        <span
          aria-hidden
          className={cn(
            'size-2 rounded-full',
            loading ? 'bg-fg-subtle' : issues ? 'bg-danger shadow-[0_0_0_3px_var(--danger-soft)]' : 'bg-success shadow-[0_0_0_3px_var(--success-soft)]',
          )}
        />
        {/* On a phone the dot says it, with the count beside it when there are issues. */}
        <span className={cn(!issues && 'hidden sm:inline')}>
          {loading ? 'Status' : issues ? <>{issues}<span className="hidden sm:inline"> {issues === 1 ? 'issue' : 'issues'}</span></> : 'Operational'}
        </span>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[340px]">
        {issues === 0 ? (
          <div className="flex flex-col items-center px-6 py-7 text-center">
            <CircleCheck className="size-7 text-success" />
            <p className="mt-2.5 text-lead font-semibold">All systems operational</p>
            <p className="mt-1 text-caption text-fg-muted">
              {projects.data?.length ?? 0} projects · {nodes.data?.length ?? 0} {nodes.data?.length === 1 ? 'server' : 'servers'} online
            </p>
          </div>
        ) : (
          <div className="max-h-[420px] overflow-y-auto py-1.5">
            {failing.length > 0 && (
              <IssueGroup title="Projects">
                {failing.map((p) => (
                  <FailingProject key={p.id} project={p} />
                ))}
              </IssueGroup>
            )}
            {offline.length > 0 && (
              <IssueGroup title="Servers">
                {offline.map((n) => (
                  <Link key={n.id} to="/nodes/$nodeId" params={{ nodeId: n.id }} className="flex items-center gap-3 rounded-control px-3 py-2 hover:bg-surface-2">
                    <Server className="size-4 text-fg-muted" />
                    <span className="flex-1 text-body font-medium">{n.name}</span>
                    <span className="text-caption text-danger">Offline</span>
                  </Link>
                ))}
              </IssueGroup>
            )}
          </div>
        )}
      </PopoverContent>
    </PopoverRoot>
  )
}

function IssueGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="px-1.5 pb-1">
      <h3 className="px-3 pt-2 pb-1 text-micro font-semibold text-fg-subtle">{title}</h3>
      {children}
    </section>
  )
}

function FailingProject({ project: p }: { project: ProjectListItem }) {
  const broken = (p.preview ?? []).filter((s) => s.status === 'failed' || s.status === 'crashed')
  return (
    <div className="rounded-control px-3 py-2">
      <Link to="/projects/$projectId" params={{ projectId: p.id }} search={{}} className="text-body font-medium hover:underline">
        {p.name}
      </Link>
      <ul className="mt-1 flex flex-col gap-0.5">
        {broken.map((s) => (
          <li key={s.id}>
            <Link
              to="/projects/$projectId"
              params={{ projectId: p.id }}
              search={{ service: s.id }}
              className="flex items-center gap-2 rounded-xs py-0.5 text-caption text-fg-muted hover:text-fg"
            >
              <span className="size-1.5 rounded-full bg-danger" aria-hidden />
              <span className="flex-1 truncate">{s.name}</span>
              <span className="text-danger">{s.status}</span>
              <ArrowRight className="size-3" />
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ---- search -------------------------------------------------------------------------------------

/** ⌘K outside a project: go to any project or service, or start something new. */
function GlobalSearch({
  open,
  onOpenChange,
  onNewProject,
  onImport,
  onDeleted,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  onNewProject: () => void
  onImport: () => void
  onDeleted: () => void
}) {
  const projects = useProjects()
  const gone = useDeleted().data?.items.length ?? 0
  const navigate = useNavigate()
  const isAdmin = useIsAdmin()
  const scrollable = useListScroll()
  const go = (fn: () => void) => {
    onOpenChange(false)
    fn()
  }
  const all = projects.data ?? []
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <RD.Portal>
        <RD.Overlay className="fixed inset-0 z-50 bg-overlay backdrop-blur-[6px] animate-fade-in" />
        <RD.Content
          aria-describedby={undefined}
          className="fixed top-3 left-1/2 z-50 w-[calc(100vw-1.5rem)] max-w-[640px] sm:top-[14vh] sm:w-[calc(100vw-2rem)] -translate-x-1/2 overflow-hidden rounded-panel bg-material shadow-float backdrop-blur-2xl backdrop-saturate-150 animate-scale-in focus:outline-none"
        >
          <RD.Title className="sr-only">Search</RD.Title>
          <Command filter={paletteFilter} label="Search" loop className="flex flex-col">
            <div className="flex items-center gap-2 border-b border-border px-3.5">
              <Search className="size-4 text-fg-subtle" aria-hidden />
              <Command.Input
                autoFocus
                placeholder="Go to a project or service"
                className="h-14 min-w-0 flex-1 bg-transparent text-title text-fg placeholder:text-fg-subtle focus:outline-none"
              />
              <span className="hidden pointer-fine:contents"><Kbd>Esc</Kbd></span>
            </div>
            <Command.List ref={scrollable} className="max-h-[min(60dvh,460px)] overflow-y-auto overscroll-contain p-1.5">
              <Command.Empty className="px-3 py-8 text-center text-body text-fg-muted">No results.</Command.Empty>
              <SearchGroup heading="Projects">
                {all.map((p) => (
                  <SearchItem
                    key={p.id}
                    value={`project ${p.name} ${p.description}`}
                    onSelect={() => go(() => void navigate({ to: '/projects/$projectId', params: { projectId: p.id }, search: {} }))}
                  >
                    <ProjectLogo logo={p.logo} className="size-7 rounded-control" />
                    <span className="min-w-0 flex-1 truncate">{p.name}</span>
                    <span className="text-caption text-fg-subtle">{(p.preview ?? []).length} services</span>
                  </SearchItem>
                ))}
              </SearchGroup>
              <SearchGroup heading="Services">
                {all.flatMap((p) =>
                  (p.preview ?? []).map((s) => (
                    <SearchItem
                      key={s.id}
                      value={`service ${s.name} ${p.name} ${s.id}`}
                      onSelect={() =>
                        go(() => void navigate({ to: '/projects/$projectId', params: { projectId: p.id }, search: { service: s.id } }))
                      }
                    >
                      <ServiceIcon service={{ kind: s.kind, template: s.template, icon: s.icon }} source={{ type: s.sourceType, repo: s.repo } as SourceConfig} size="sm" />
                      <span className="min-w-0 flex-1 truncate">{s.name}</span>
                      <span className="truncate text-caption text-fg-subtle">{p.name}</span>
                    </SearchItem>
                  )),
                )}
              </SearchGroup>
              <SearchGroup heading="Go to">
                <SearchItem value="go projects" onSelect={() => go(() => void navigate({ to: '/' }))}>
                  <FolderKanban className="size-4 text-fg-muted" />
                  Projects
                </SearchItem>
                {isAdmin && (
                  <SearchItem value="go servers nodes" onSelect={() => go(() => void navigate({ to: '/nodes' }))}>
                    <Server className="size-4 text-fg-muted" />
                    Servers
                  </SearchItem>
                )}
                <SearchItem value="go agents ai mcp claude cursor codex" onSelect={() => go(() => void navigate({ to: '/agents' }))}>
                  <Bot className="size-4 text-fg-muted" />
                  Agents
                </SearchItem>
                <SearchItem value="go settings" onSelect={() => go(() => void navigate({ to: '/settings' }))}>
                  <Settings className="size-4 text-fg-muted" />
                  Settings
                </SearchItem>
                {gone > 0 && (
                  <SearchItem value="go recently deleted put back restore undo trash" onSelect={() => go(onDeleted)}>
                    <Trash2 className="size-4 text-fg-muted" />
                    Recently Deleted
                  </SearchItem>
                )}
              </SearchGroup>
              <SearchGroup heading="Create">
                <SearchItem value="new project create" onSelect={() => go(onNewProject)}>
                  <Plus className="size-4 text-fg-muted" />
                  New Project…
                </SearchItem>
                <SearchItem value="import railway" onSelect={() => go(onImport)}>
                  <Download className="size-4 text-fg-muted" />
                  Import from Railway…
                </SearchItem>
              </SearchGroup>
            </Command.List>
          </Command>
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}

/**
 * The dialog's scroll lock cancels wheel and touch scrolling it does not trace to the dialog, and
 * over the projects page it cancelled the list's own: the list keeps its scroll events to itself
 * (the page behind stays still, as overscroll-contain keeps it).
 */
function useListScroll() {
  const [el, setEl] = useState<HTMLDivElement | null>(null)
  useEffect(() => {
    if (!el) return
    const keep = (e: Event) => e.stopPropagation()
    el.addEventListener('wheel', keep, { passive: true })
    el.addEventListener('touchmove', keep, { passive: true })
    return () => {
      el.removeEventListener('wheel', keep)
      el.removeEventListener('touchmove', keep)
    }
  }, [el])
  return setEl
}

function SearchGroup({ heading, children }: { heading: string; children: ReactNode }) {
  return (
    <Command.Group
      heading={heading}
      className="[&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:pt-2.5 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-fg-subtle"
    >
      {children}
    </Command.Group>
  )
}

function SearchItem({ value, onSelect, children }: { value: string; onSelect: () => void; children: ReactNode }) {
  return (
    <Command.Item
      value={value}
      onSelect={onSelect}
      className="flex h-10 cursor-default items-center gap-3 rounded-control px-3 text-lead outline-none select-none data-[selected=true]:bg-surface-3"
    >
      {children}
    </Command.Item>
  )
}

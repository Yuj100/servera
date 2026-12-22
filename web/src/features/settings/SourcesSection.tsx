import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, GitBranch, ListChecks, Pencil, Plus, Settings2, Trash2, Unplug, Users } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { SourceLogo } from '@/components/SourceLogo'
import { ActionRow, EmptyRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { useGitHubReturn } from '@/lib/githubReturn'
import { useFresh, withViewTransition } from '@/lib/motion'
import { gitConnectionsQuery, githubQuery, keys, registriesQuery, useIsAdmin } from '@/lib/queries'
import type { GitConnection, GitHubStatus, RegistryCredential } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { AddSource } from './sources/AddSource'
import { newAccount, rememberAccounts } from './sources/github'
import { ChangeRegistry } from './sources/RegistryForm'
import { registryName, serverAddress, sourcesOf, type Source } from '@/lib/sources'
import { WorkspacesDialog } from './sources/WorkspacesDialog'

const FIRST = 12

type Asking = { remove: 'github' } | { remove: 'server'; server: GitConnection } | { remove: 'registry'; registry: RegistryCredential }

/**
 * Settings → Sources: the accounts that code and images come from, in one list: GitHub (ADR 0042),
 * other Git servers (ADR 0044) and container registries (ADR 0050). GitHub and the Git servers are
 * the installation's, for its administrators; the registries belong to the current workspace.
 */
export function SourcesSection() {
  const qc = useQueryClient()
  const isAdmin = useIsAdmin()
  const { current: workspace } = useWorkspace()
  const seesImages = !!workspace && workspace.role !== 'viewer'
  const managesImages = workspace?.role === 'owner' || workspace?.role === 'admin'
  const github = useQuery({ ...githubQuery, enabled: isAdmin })
  const servers = useQuery({ ...gitConnectionsQuery, enabled: isAdmin })
  const registries = useQuery({ ...registriesQuery(workspace?.id ?? ''), enabled: seesImages })
  const images = registries.data?.registries ?? []

  // Each opening mounts a fresh dialog.
  const [adding, setAdding] = useState({ open: false, n: 0 })
  const [changing, setChanging] = useState<{ open: boolean; registry: RegistryCredential; n: number } | null>(null)
  const [sharing, setSharing] = useState<{ open: boolean; source: Source; n: number } | null>(null)
  const [asking, setAsking] = useState<Asking | null>(null)
  const [all, setAll] = useState(false)
  const [fresh, markFresh] = useFresh(2400)

  // Back from GitHub: the account that is new lights up in the list.
  useGitHubReturn(() => {
    void qc.fetchQuery(githubQuery).then((status) => {
      const account = newAccount(status)
      if (!account) return void toast.success('GitHub is connected')
      setAll(true)
      markFresh(`github-${account.id}`)
    })
  })

  // Back with the browser's own button, the page is as it was left: still on its way to GitHub.
  useEffect(() => {
    const again = (e: PageTransitionEvent) => {
      if (e.persisted) window.location.reload()
    }
    window.addEventListener('pageshow', again)
    return () => window.removeEventListener('pageshow', again)
  }, [])

  const install = useMutation({
    mutationFn: api.githubInstallLink,
    onSuccess: (l) => {
      if (github.data) rememberAccounts(github.data)
      window.location.assign(l.url)
    },
  })
  const approve = useMutation({ mutationFn: api.githubApprove, onSuccess: () => qc.invalidateQueries({ queryKey: keys.github }) })
  const remove = useMutation({
    mutationFn: (a: Asking) =>
      a.remove === 'github' ? api.githubDisconnect() : a.remove === 'server' ? api.deleteGitConnection(a.server.id) : api.deleteRegistry(workspace!.id, a.registry.id),
    // The row leaves in place (a view transition) before the list is fetched again.
    onSuccess: (_, a) => {
      setAsking(null)
      withViewTransition(() => {
        if (a.remove === 'github') qc.setQueryData<GitHubStatus>(keys.github, (d) => (d ? { ...d, configured: false, app: undefined, error: undefined, installations: [] } : d))
        else if (a.remove === 'server') qc.setQueryData<GitConnection[]>(keys.gitConnections, (d) => d?.filter((c) => c.id !== a.server.id))
        else qc.setQueryData(registriesQuery(workspace!.id).queryKey, (d) => (d ? { ...d, registries: d.registries.filter((r) => r.id !== a.registry.id) } : d))
      })
      void qc.invalidateQueries({ queryKey: keys.github })
      void qc.invalidateQueries({ queryKey: keys.gitConnections })
      if (workspace) void qc.invalidateQueries({ queryKey: keys.registries(workspace.id) })
    },
  })

  if ((isAdmin && (github.isPending || servers.isPending)) || (seesImages && registries.isPending)) return <SkeletonRows rows={3} mark />

  const list = sourcesOf(github.data, servers.data ?? [], images)
  const shown = all || list.length <= FIRST + 2 ? list : list.slice(0, FIRST)
  const failed: Array<{ title: string; mark: ReactNode; query: { error: Error | null; refetch: () => unknown } }> = [
    { title: 'GitHub', mark: <SourceLogo kind="github" />, query: github },
    { title: 'Git servers', mark: <GitBranch aria-hidden className="size-5 text-fg-muted" />, query: servers },
    { title: 'Container registries', mark: <SourceLogo kind="registry" />, query: registries },
  ].filter((f) => f.query.error)
  const workspaces = github.data?.workspaces ?? []
  const add = () => setAdding((x) => ({ open: true, n: x.n + 1 }))
  const canAdd = isAdmin || managesImages

  return (
    <>
      <Group>
        {shown.map((s) => (
          <div key={s.id} style={{ viewTransitionName: `source-${s.id}` }} className={cn(fresh === s.id && 'animate-row-fresh')}>
            <SourceRow
              s={s}
              status={github.data}
              managesImages={managesImages}
              installing={install.isPending || install.isSuccess}
              onInstall={() => install.mutate()}
              approving={approve.isPending && approve.variables === s.name}
              onApprove={(account) => approve.mutate(account)}
              onWorkspaces={workspaces.length > 1 ? () => setSharing((x) => ({ open: true, source: s, n: (x?.n ?? 0) + 1 })) : undefined}
              onChange={(registry) => setChanging((x) => ({ open: true, registry, n: (x?.n ?? 0) + 1 }))}
              onRemove={setAsking}
            />
          </div>
        ))}
        {failed.map((f) => (
          <Row key={f.title} lead={f.mark} title={f.title} note={errorMessage(f.query.error)} tone="danger">
            <Button size="sm" onClick={() => void f.query.refetch()}>
              Try Again
            </Button>
          </Row>
        ))}
        {shown.length < list.length && <ActionRow onPress={() => setAll(true)}>Show {list.length - shown.length} More</ActionRow>}
        {list.length === 0 && failed.length === 0 ? (
          <EmptyRow
            action={
              canAdd && (
                <Button variant="primary" size="sm" onClick={add}>
                  {isAdmin ? 'Add Source' : 'Add Registry'}
                </Button>
              )
            }
          >
            {isAdmin ? 'Only public repositories and images so far' : 'Only public images so far'}
          </EmptyRow>
        ) : (
          canAdd && (
            <ActionRow icon={<Plus />} onPress={add}>
              {isAdmin ? 'Add Source' : 'Add Registry'}
            </ActionRow>
          )
        )}
      </Group>

      <AddSource
        key={`add-${adding.n}`}
        open={adding.open}
        onOpenChange={(open) => setAdding((x) => ({ ...x, open }))}
        github={github.data}
        workspace={managesImages ? workspace : undefined}
        registries={images}
        manyWorkspaces={workspaces.length > 1}
        installing={install.isPending || install.isSuccess}
        onInstall={() => install.mutate()}
        onAdded={(id) => {
          setAll(true)
          markFresh(id)
        }}
      />
      {changing && workspace && (
        <ChangeRegistry
          key={`change-${changing.n}`}
          workspace={workspace}
          registry={changing.registry}
          registries={images}
          open={changing.open}
          onOpenChange={(open) => setChanging((x) => x && { ...x, open })}
          onSaved={(id) => markFresh(`registry-${id}`)}
        />
      )}
      {sharing?.source.account && (
        <WorkspacesDialog
          key={`share-${sharing.n}`}
          account={sharing.source.account}
          name={'server' in sharing.source.of ? sharing.source.where : sharing.source.name}
          workspaces={workspaces}
          every={list.flatMap((s) => s.account ?? [])}
          open={sharing.open}
          onOpenChange={(open) => setSharing((x) => x && { ...x, open })}
        />
      )}
      <RemoveDialog asking={asking} accounts={github.data?.installations?.map((i) => i.account) ?? []} loading={remove.isPending} onCancel={() => setAsking(null)} onConfirm={() => asking && remove.mutate(asking)} />
    </>
  )
}

function SourceRow({
  s,
  status,
  managesImages,
  installing,
  onInstall,
  approving,
  onApprove,
  onWorkspaces,
  onChange,
  onRemove,
}: {
  s: Source
  status: GitHubStatus | undefined
  managesImages: boolean
  installing: boolean
  onInstall: () => void
  approving: boolean
  onApprove: (account: string) => void
  onWorkspaces?: () => void
  onChange: (r: RegistryCredential) => void
  onRemove: (a: Asking) => void
}) {
  const app = status?.app
  const share = onWorkspaces && s.account && (
    <MenuItem icon={<Users />} onSelect={onWorkspaces}>
      Workspaces…
    </MenuItem>
  )
  let action: ReactNode
  let menu: ReactNode
  if ('installation' in s.of) {
    const i = s.of.installation
    if (!i.approved) {
      action = (
        <Button size="sm" loading={approving} onClick={() => onApprove(i.account)}>
          Approve
        </Button>
      )
    } else if (i.missingPermissions?.length) action = <OnGitHub href={app?.permissionsUrl}>Allow on GitHub</OnGitHub>
    menu = (
      <>
        <MenuLink icon={<ListChecks />} href={i.htmlUrl}>
          Choose Repositories
        </MenuLink>
        {share}
        <MenuLink icon={<ExternalLink />} href={`https://github.com/${encodeURIComponent(i.account)}`}>
          Open on GitHub
        </MenuLink>
      </>
    )
  } else if ('server' in s.of) {
    const c = s.of.server
    menu = (
      <>
        {share}
        <MenuLink icon={<ExternalLink />} href={c.baseUrl}>
          Open {serverAddress(c.baseUrl).replace(/^http:\/\//, '')}
        </MenuLink>
        <MenuSeparator />
        <MenuItem icon={<Trash2 />} danger onSelect={() => onRemove({ remove: 'server', server: c })}>
          Remove…
        </MenuItem>
      </>
    )
  } else if ('registry' in s.of) {
    const r = s.of.registry
    menu = managesImages && (
      <>
        <MenuItem icon={<Pencil />} onSelect={() => onChange(r)}>
          Change Credentials…
        </MenuItem>
        <MenuSeparator />
        <MenuItem icon={<Trash2 />} danger onSelect={() => onRemove({ remove: 'registry', registry: r })}>
          Remove…
        </MenuItem>
      </>
    )
  } else if ('token' in s.of) menu = share
  else if (!status?.error) {
    action = (
      <Button size="sm" loading={installing} onClick={onInstall}>
        Install
      </Button>
    )
  }
  // The app stands behind each of its accounts.
  if (app && ('installation' in s.of || 'app' in s.of)) {
    menu = (
      <>
        {menu}
        {menu && <MenuSeparator />}
        <MenuLink icon={<Settings2 />} href={app.htmlUrl}>
          App Settings on GitHub
        </MenuLink>
        <MenuItem icon={<Unplug />} onSelect={() => onRemove({ remove: 'github' })}>
          Disconnect GitHub…
        </MenuItem>
      </>
    )
  }
  return (
    <Row
      lead={<SourceLogo kind={s.logo} />}
      // Where it is stands at the row's end, or under the name when both do not fit.
      title={
        <span className="flex flex-wrap items-baseline gap-x-4 whitespace-normal">
          <span className="min-w-0 grow break-words">{s.name}</span>
          {!action && <span className="min-w-0 font-normal break-words text-fg-muted">{s.where}</span>}
        </span>
      }
      note={
        s.trouble && (
          <>
            {s.trouble.text}
            {action && <span className="mt-2.5 mb-1 block sm:hidden">{action}</span>}
          </>
        )
      }
      tone={s.trouble?.tone}
      menuLabel={`More for ${s.name}`}
      menu={menu}
    >
      {action && <span className="max-sm:hidden">{action}</span>}
    </Row>
  )
}

/** A step that is taken on GitHub, in a tab of its own. */
function OnGitHub({ href, children }: { href: string | undefined; children: string }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="inline-flex rounded-full">
      <Button size="sm" tabIndex={-1}>
        {children}
      </Button>
    </a>
  )
}

function MenuLink({ icon, href, children }: { icon: ReactNode; href: string; children: ReactNode }) {
  return (
    <MenuItem icon={icon} onSelect={() => window.open(href, '_blank', 'noopener,noreferrer')}>
      {children}
    </MenuItem>
  )
}

function RemoveDialog({ asking, accounts, loading, onCancel, onConfirm }: { asking: Asking | null; accounts: string[]; loading: boolean; onCancel: () => void; onConfirm: () => void }) {
  // What was asked stays in words while the dialog fades out.
  const [last, setLast] = useState(asking)
  if (asking && asking !== last) setLast(asking)
  const text = !last
    ? { title: '', description: '', label: 'Remove' }
    : last.remove === 'github'
      ? {
          title: 'Disconnect GitHub?',
          description: `Servera forgets its app${accounts.length > 0 ? ` and with it ${accounts.length > 3 ? pluralize(accounts.length, 'account') : accounts.join(', ')}` : ''}. Private repositories cannot be built again until you connect GitHub anew; what runs keeps running. The app itself stays on GitHub: delete it there if you no longer need it.`,
          label: 'Disconnect',
        }
      : last.remove === 'server'
        ? {
            title: `Remove ${last.server.account} on ${serverAddress(last.server.baseUrl)}?`,
            description: 'Servera takes its webhooks there away. Services from its private repositories cannot be built again; what runs keeps running.',
            label: 'Remove',
          }
        : {
            title: `Remove ${last.registry.username} on ${registryName(last.registry.registry)}?`,
            description: last.registry.usedBy
              ? `${pluralize(last.registry.usedBy, 'service pulls its image', 'services pull their images')} with it. What runs keeps running, but cannot pull its image again, on a deploy or a move to another server.`
              : 'No service uses it now.',
            label: 'Remove',
          }
  return (
    <ConfirmDialog
      open={asking !== null}
      onOpenChange={(o) => !o && onCancel()}
      title={<span className="break-words">{text.title}</span>}
      description={text.description}
      confirmLabel={text.label}
      danger={last?.remove !== 'github'}
      loading={loading}
      onConfirm={onConfirm}
    />
  )
}

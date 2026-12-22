import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Package, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import docker from '@/assets/logos/docker.svg'
import { GitHubMark, GitProviderMark } from '@/components/GitProviderMark'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Ext, Steps } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFresh } from '@/lib/motion'
import { keys, registriesQuery } from '@/lib/queries'
import type { ChannelProblem, RegistryCredential, Workspace } from '@/lib/types'
import { Section, listClass } from '@/components/OldPane'

/**
 * Settings → Workspace → Registries (ADR 0050): credentials for private container images. A service
 * whose image comes from a registry here pulls it with these; anything else is pulled anonymously.
 * Members see what is set up (it explains a service's pulls); owners and admins change it.
 */
export function RegistriesSection({ workspace }: { workspace: Workspace }) {
  const canManage = workspace.role === 'owner' || workspace.role === 'admin'
  const qc = useQueryClient()
  const key = keys.registries(workspace.id)
  const data = useQuery(registriesQuery(workspace.id))
  const reload = () => qc.invalidateQueries({ queryKey: key })
  // The dialog: closed, adding (null) or changing a set. Each opening mounts a fresh one.
  const [dialog, setDialog] = useState<{ open: boolean; registry: RegistryCredential | null; n: number }>({ open: false, registry: null, n: 0 })
  const openDialog = (registry: RegistryCredential | null) => setDialog((x) => ({ open: true, registry, n: x.n + 1 }))
  const [removing, setRemoving] = useState<RegistryCredential | null>(null)
  const [fresh, markFresh] = useFresh(2400)
  const remove = useMutation({
    mutationFn: (id: string) => api.deleteRegistry(workspace.id, id),
    onSuccess: () => {
      setRemoving(null)
      void reload()
    },
  })

  if (data.isPending) return <SkeletonRows rows={2} />
  if (data.isError) return <ErrorState message={errorMessage(data.error)} onRetry={() => void data.refetch()} />
  const registries = data.data.registries

  return (
    <div className="flex flex-col gap-10">
      <Section
        title="Credentials"
        count={registries.length || undefined}
        info="An image is pulled with the credentials whose registry its name starts with; the longest match wins, so ghcr.io/acme comes before ghcr.io. Public images need none. Tokens are stored encrypted and never shown again."
        action={
          canManage && (
            <Button size="sm" variant="primary" onClick={() => openDialog(null)}>
              Add Registry
            </Button>
          )
        }
      >
        {registries.length === 0 ? (
          <p className="border-b border-border py-5 text-body text-fg-muted">
            No private registries. Images from public ones pull as they are.
          </p>
        ) : (
          <ul className={listClass}>
            {registries.map((r) => (
              <li
                key={r.id}
                className={cn('group flex items-center gap-3.5 px-3 py-3 transition-colors hover:bg-surface-2/60', fresh === r.id && 'animate-row-fresh')}
              >
                <RegistryMark registry={r.registry} className="size-5 shrink-0" />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-mono text-body font-medium">{r.registry}</p>
                  <p className="truncate text-caption text-fg-muted">
                    as {r.username} · {r.usedBy === 0 ? 'no service uses it yet' : r.usedBy === 1 ? 'pulls 1 service’s image' : `pulls ${r.usedBy} services’ images`}
                  </p>
                </div>
                {canManage && (
                  <MenuRoot>
                    <MenuTrigger asChild>
                      <IconButton size="sm" label={`More for ${r.registry}`}>
                        <Ellipsis className="size-4" />
                      </IconButton>
                    </MenuTrigger>
                    <MenuContent align="end">
                      <MenuItem icon={<Pencil />} onSelect={() => openDialog(r)}>
                        Change Credentials
                      </MenuItem>
                      <MenuSeparator />
                      <MenuItem danger icon={<Trash2 />} onSelect={() => setRemoving(r)}>
                        Remove
                      </MenuItem>
                    </MenuContent>
                  </MenuRoot>
                )}
              </li>
            ))}
          </ul>
        )}
      </Section>

      <RegistryDialog
        key={dialog.n}
        open={dialog.open}
        onOpenChange={(open) => setDialog((x) => ({ ...x, open }))}
        workspace={workspace}
        registry={dialog.registry}
        onSaved={(r) => {
          markFresh(r.id)
          void reload()
        }}
      />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={`Remove the credentials for ${removing?.registry}?`}
        description={
          removing?.usedBy
            ? `${removing.usedBy === 1 ? 'The service' : `The ${removing.usedBy} services`} that use them keep running, but cannot pull their image again: on the next deploy, or a move to another server.`
            : 'No service uses them now.'
        }
        confirmLabel="Remove"
        loading={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing.id)}
      />
    </div>
  )
}

/** The registries people use most, each with where its token comes from. */
const KINDS = [
  { id: 'ghcr', label: 'GitHub', host: 'ghcr.io', note: 'ghcr.io' },
  { id: 'dockerhub', label: 'Docker Hub', host: 'docker.io', note: 'docker.io' },
  { id: 'gitlab', label: 'GitLab', host: 'registry.gitlab.com', note: 'registry.gitlab.com' },
  { id: 'other', label: 'Other', host: '', note: 'Any other registry' },
] as const
type Kind = (typeof KINDS)[number]['id']

/**
 * Adding or changing a set of credentials. Saving signs in to the registry first, so a wrong token
 * is caught here, not on a deploy; Save Anyway keeps it regardless (a registry on a private
 * network, which the control plane may not reach).
 */
function RegistryDialog({
  open,
  onOpenChange,
  workspace,
  registry,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspace: Workspace
  registry: RegistryCredential | null
  onSaved: (r: RegistryCredential) => void
}) {
  const [kind, setKind] = useState<Kind | null>(registry ? 'other' : null)
  const [host, setHost] = useState(registry?.registry ?? '')
  const [username, setUsername] = useState(registry?.username ?? '')
  const [password, setPassword] = useState('')
  const [problem, setProblem] = useState<{ p: ChannelProblem; raw: string } | null>(null)
  const edited = (f: () => void) => {
    f()
    setProblem(null)
  }
  const save = useMutation({
    mutationFn: (skipCheck: boolean) =>
      registry
        ? api.updateRegistry(workspace.id, registry.id, { username, password, skipCheck })
        : api.createRegistry(workspace.id, { registry: host, username, password, skipCheck }),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => {
      if (r.registry) {
        onSaved(r.registry)
        onOpenChange(false)
      } else if (r.error) {
        setProblem({ p: r.problem ?? { summary: r.error }, raw: r.error })
      }
    },
    onError: (e) => setProblem({ p: { summary: errorMessage(e) }, raw: '' }),
  })
  const pick = (k: Kind) => {
    setKind(k)
    setHost(KINDS.find((x) => x.id === k)!.host)
  }
  // What the typed registry covers: a whole host, or a namespace in it.
  const typed = host.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/+$/, '')
  const base = typed.split('/')[0]
  const scoped = typed.includes('/') ? typed : ''

  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={registry ? registry.registry : kind ? KINDS.find((x) => x.id === kind)!.label : 'Add a registry'}>
        {!kind ? (
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {KINDS.map((k, i) => (
              <button
                key={k.id}
                type="button"
                autoFocus={i === 0}
                onClick={() => pick(k.id)}
                className="flex items-center gap-3 rounded-card px-3.5 py-3 text-left shadow-[inset_0_0_0_1px_var(--border)] transition-colors hover:bg-surface-2"
              >
                <RegistryMark registry={k.host} className="size-5 shrink-0" />
                <span className="min-w-0">
                  <span className="block text-body font-medium">{k.label}</span>
                  <span className="block truncate text-caption text-fg-muted">{k.note}</span>
                </span>
              </button>
            ))}
          </div>
        ) : (
          <form
            id="registry-form"
            className="flex flex-col gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              // Nothing changed: nothing to sign in with again.
              if (registry && username.trim() === registry.username && !password) onOpenChange(false)
              else save.mutate(false)
            }}
          >
            {!registry && <TokenSteps host={base} />}
            {!registry && (
              <Field
                label="Registry"
                htmlFor="rg-host"
                hint={
                  !base
                    ? 'Its host, such as registry.example.com, and optionally a namespace in it.'
                    : scoped
                      ? `Only images under ${scoped} use these.`
                      : `${base} covers every image there; add an owner (${base}/acme) to use these only for its images.`
                }
              >
                <Input id="rg-host" required spellCheck={false} autoFocus={kind === 'other'} className="font-mono" placeholder="registry.example.com" value={host} onChange={(e) => edited(() => setHost(e.target.value))} />
              </Field>
            )}
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field label="Username" htmlFor="rg-user">
                <Input
                  id="rg-user"
                  required
                  spellCheck={false}
                  autoComplete="off"
                  autoFocus={kind !== 'other' || !!registry}
                  value={username}
                  onChange={(e) => edited(() => setUsername(e.target.value))}
                />
              </Field>
              <Field label={base === 'docker.io' || base === 'ghcr.io' ? 'Access token' : 'Password or token'} htmlFor="rg-token" hint={registry ? 'Leave empty to keep it' : undefined}>
                <Input
                  id="rg-token"
                  type="password"
                  required={!registry}
                  autoComplete="new-password"
                  placeholder={registry ? 'Unchanged' : undefined}
                  value={password}
                  onChange={(e) => edited(() => setPassword(e.target.value))}
                />
              </Field>
            </div>
            {problem && <ProblemNote problem={problem.p} raw={problem.raw} />}
          </form>
        )}
        {kind && (
          <DialogFooter>
            {registry ? (
              <Button variant="ghost" onClick={() => onOpenChange(false)}>
                Cancel
              </Button>
            ) : (
              <Button
                variant="ghost"
                onClick={() => {
                  setKind(null)
                  setProblem(null)
                }}
              >
                Back
              </Button>
            )}
            {problem?.raw && (
              <Button variant="ghost" disabled={save.isPending} onClick={() => save.mutate(true)}>
                Save Anyway
              </Button>
            )}
            <Button type="submit" form="registry-form" variant="primary" loading={save.isPending}>
              {registry ? 'Save' : 'Add Registry'}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** Where the token comes from, for the registries whose way is known; nothing for others. */
function TokenSteps({ host }: { host: string }) {
  switch (host) {
    case 'ghcr.io':
      return (
        <Steps>
          <>
            On GitHub, make a <Ext href="https://github.com/settings/tokens/new?scopes=read:packages&description=Servera">personal access token (classic)</Ext> with read:packages
          </>
          <>Use your GitHub username with it</>
        </Steps>
      )
    case 'docker.io':
      return (
        <Steps>
          <>
            On Docker Hub, make a <Ext href="https://app.docker.com/settings/personal-access-tokens">personal access token</Ext> with read-only access
          </>
          <>Use your Docker Hub username with it</>
        </Steps>
      )
    case 'registry.gitlab.com':
      return (
        <Steps>
          <>
            In the project or group, make a <Ext href="https://docs.gitlab.com/user/project/deploy_tokens/">deploy token</Ext> with read_registry
          </>
          <>Use the username GitLab gives the token</>
        </Steps>
      )
  }
  return null
}

/** A registry's mark: GitHub, Docker Hub and GitLab by their own; a package for the rest. */
export function RegistryMark({ registry, className }: { registry: string; className?: string }) {
  const host = registry.split('/')[0]
  if (host === 'ghcr.io') return <GitHubMark className={className} />
  if (host === 'registry.gitlab.com') return <GitProviderMark provider="gitlab" className={className} />
  if (host === 'docker.io') return <img src={docker} alt="" aria-hidden className={cn('object-contain', className)} />
  return <Package className={cn('text-fg-muted', className)} aria-hidden />
}

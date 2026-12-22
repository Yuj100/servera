import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Settings2, Webhook } from 'lucide-react'
import { GitHubAvatar } from '@/components/GitHubAvatar'
import { GitHubMark as Github } from '@/components/ServiceIcon'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Tooltip } from '@/components/ui/Tooltip'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { githubAccounts } from '@/lib/githubAccounts'
import { useGitHubReturn } from '@/lib/githubReturn'
import { GitServersSection } from './GitServersSection'
import type { GitHubStatus } from '@/lib/types'
import { gitConnectionsQuery, githubQuery, keys } from '@/lib/queries'
import { GitHubAccountMark } from '@/components/GitHubAccounts'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { Dot, Section, listClass } from '@/components/OldPane'

const queryKey = keys.github

/** Submits the app manifest to GitHub with a real form POST (GitHub's manifest flow). */
function postManifest(url: string, manifest: Record<string, unknown>) {
  const form = document.createElement('form')
  form.method = 'POST'
  form.action = url
  const input = document.createElement('input')
  input.type = 'hidden'
  input.name = 'manifest'
  input.value = JSON.stringify(manifest)
  form.appendChild(input)
  document.body.appendChild(form)
  form.submit()
}

export function GitHubSection() {
  const qc = useQueryClient()
  const status = useQuery(githubQuery)
  const [org, setOrg] = useState('')
  // Other accounts may install it: more than one organization, or people (ADR 0042).
  const [shared, setShared] = useState(false)
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)

  useGitHubReturn()

  const create = useMutation({
    // GitHub sends the browser back to where this started: Add, or Settings.
    mutationFn: () => api.githubManifest(org.trim() || undefined, window.location.pathname === '/new' ? 'new' : 'settings', shared),
    onSuccess: (m) => postManifest(m.url, m.manifest),
  })
  const install = useMutation({
    mutationFn: api.githubInstallLink,
    onSuccess: (l) => window.location.assign(l.url),
  })
  const approve = useMutation({
    mutationFn: api.githubApprove,
    onSuccess: (_, account) => {
      toast.success(`${account} can be used by workspaces with every account`)
      void qc.invalidateQueries({ queryKey })
    },
  })
  const disconnect = useMutation({
    mutationFn: api.githubDisconnect,
    onSuccess: () => {
      setConfirmDisconnect(false)
      toast.success('GitHub App disconnected from Servera')
      void qc.invalidateQueries({ queryKey })
    },
  })

  const st = status.data
  return (
    <div className="flex flex-col gap-10">
      <Section
        title="GitHub"
        info="A private GitHub App that you own gives Servera read access to the repositories you choose, deploys on every push, and shows each deployment's result next to its commit. Public repositories build without it."
        action={
          st?.configured &&
          (st.app?.public === false ? (
            // GitHub installs a private app only on its owner's account: it is made public there first.
            <Tooltip content={`GitHub installs a private app only on ${st.app.owner}. Make it public on GitHub, then install it.`}>
              <a href={st.app.advancedUrl} target="_blank" rel="noreferrer" className="inline-flex">
                <Button size="sm" icon={<ExternalLink className="size-3.5" />}>
                  Allow Other Accounts
                </Button>
              </a>
            </Tooltip>
          ) : (
            <Button size="sm" loading={install.isPending} onClick={() => install.mutate()}>
              Install on Another Account
            </Button>
          ))
        }
      >
        {status.isPending ? (
          <SkeletonRows rows={2} />
        ) : status.isError ? (
          <ErrorState message={errorMessage(status.error)} onRetry={() => void status.refetch()} />
        ) : !st!.configured ? (
          <div className="flex flex-col gap-4">
            <p className="flex items-center gap-2.5 text-lead">
              <Dot tone="neutral" />
              <span className="font-medium">No GitHub App yet</span>
              <span className="text-fg-muted">· public repositories only</span>
            </p>
            <form
              className="flex items-end gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                create.mutate()
              }}
            >
              <Field label="Organization" htmlFor="gh-org" hint="Leave empty to create the app on your personal account." className="max-w-sm flex-1">
                <Input id="gh-org" value={org} onChange={(e) => setOrg(e.target.value)} placeholder="my-company" />
              </Field>
              <Button type="submit" variant="primary" icon={<Github className="size-4" />} loading={create.isPending} className="mb-6">
                Create GitHub App
              </Button>
            </form>
            <button
              type="button"
              role="checkbox"
              aria-checked={shared}
              onClick={() => setShared((v) => !v)}
              className="-mt-2 flex max-w-sm items-start gap-2.5 text-left"
            >
              <span className="mt-0.5">
                <CheckboxMark checked={shared} />
              </span>
              <span>
                <span className="block text-body font-medium">Other accounts can install it</span>
                <span className="block text-caption text-fg-muted">For more than one organization or person.</span>
              </span>
            </button>
            {!st!.webhooks && (
              <p className="flex items-start gap-2 text-caption text-fg-muted">
                <Webhook className="mt-0.5 size-3.5 shrink-0" />
                <span>
                  {st!.publicUrl} is not reachable from the internet, so the app is made without webhooks: new commits are picked up within 30
                  seconds instead. Webhooks turn on when Servera runs on a public HTTPS domain.
                </span>
              </p>
            )}
          </div>
        ) : (
          <div className="flex flex-col gap-4">
            <div className="-mx-3 flex flex-wrap items-center gap-x-3.5 gap-y-2 px-3 py-3">
              <Github className="size-7 shrink-0 text-fg" />
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium">{st!.app?.name}</p>
                <p className="flex items-center gap-1.5 text-caption text-fg-muted">
                  Owned by
                  {st!.app?.owner && <GitHubAvatar login={st!.app.owner} px={16} />}
                  <span className="text-fg">{st!.app?.owner}</span>
                </p>
              </div>
              {/* On a phone the app's state and actions go under its name. */}
              <div className="flex items-center gap-3.5 max-sm:w-full max-sm:pl-[42px]">
              <span className="flex shrink-0 items-center gap-2 text-caption text-fg-muted">
                {st!.webhooks ? 'Deploys on push' : 'Checks every 30 s'}
                <Dot tone={st!.error ? 'danger' : 'success'} />
              </span>
              <a
                href={st!.app?.htmlUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex shrink-0 items-center gap-1 text-caption font-medium text-fg-muted hover:text-fg"
              >
                App settings <ExternalLink className="size-3" />
              </a>
              <Button size="sm" variant="ghost" className="max-sm:ml-auto" onClick={() => setConfirmDisconnect(true)}>
                Disconnect
              </Button>
              </div>
            </div>
            {st!.error && <p className="text-caption text-danger">{st!.error}</p>}
            {(st!.installations ?? []).some((i) => i.missingPermissions?.length) && (
              // An app made by an older release lacks Checks and Deployments (ADR 0064): deployments
              // show as commit statuses until its owner adds them and each account accepts.
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-control bg-warning-soft px-3.5 py-3">
                <p className="min-w-0 flex-1 text-body">
                  <span className="font-medium">GitHub can show more of each deployment.</span>{' '}
                  <span className="text-fg-muted">Allow Checks and Deployments on the app, then accept them for each account.</span>
                </p>
                <a href={st!.app?.permissionsUrl} target="_blank" rel="noreferrer" className="inline-flex">
                  <Button size="sm" icon={<ExternalLink className="size-3.5" />}>
                    Update Permissions
                  </Button>
                </a>
              </div>
            )}
            {(st!.installations ?? []).length === 0 ? (
              <p className="text-body text-fg-muted">Not installed on any account yet: install it to give Servera access to repositories.</p>
            ) : (
              <div>
                <p className="pb-1 text-caption text-fg-subtle">Installed on</p>
                <ul className={listClass}>
                  {st!.installations?.map((i) => (
                    <li key={i.id} className="flex items-center gap-3.5 px-3 py-3 transition-colors hover:bg-surface-2/60">
                      <GitHubAvatar login={i.account} organization={i.accountType === 'Organization'} />
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-body font-medium">{i.account}</p>
                        <p className="text-caption text-fg-muted">
                          {i.accountType === 'Organization' ? 'Organization' : 'Personal account'} ·{' '}
                          {i.repositorySelection === 'all' ? 'all repositories' : 'selected repositories'}
                          {i.missingPermissions?.length ? <span className="text-warning"> · permissions to accept</span> : null}
                          {!i.approved && <span className="text-warning"> · installed by itself</span>}
                        </p>
                      </div>
                      {!i.approved && (
                        <Tooltip content="It installed the app on its own. Workspaces with every account use it once approved.">
                          <Button size="sm" variant="outline" loading={approve.isPending && approve.variables === i.account} onClick={() => approve.mutate(i.account)}>
                            Approve
                          </Button>
                        </Tooltip>
                      )}
                      <Tooltip content="Choose repositories on GitHub">
                        <a
                          href={i.htmlUrl}
                          target="_blank"
                          rel="noreferrer"
                          aria-label={`Configure ${i.account}'s installation on GitHub`}
                          className="inline-flex size-8 items-center justify-center rounded-control text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
                        >
                          <Settings2 className="size-4" />
                        </a>
                      </Tooltip>
                      <Tooltip content={`${i.account} on GitHub`}>
                        <a
                          href={`https://github.com/${encodeURIComponent(i.account)}`}
                          target="_blank"
                          rel="noreferrer"
                          aria-label={`${i.account} on GitHub`}
                          className="inline-flex size-8 items-center justify-center rounded-control text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
                        >
                          <ExternalLink className="size-4" />
                        </a>
                      </Tooltip>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>
        )}
      </Section>

      <GitServersSection />
      {st && <GitHubAccessCard status={st} />}

      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect the GitHub App?"
        description="Servera forgets the app's credentials. Private repositories can no longer be built until you connect an app again. The app itself stays on GitHub; delete it there if you no longer need it."
        confirmLabel="Disconnect"
        loading={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </div>
  )
}

/**
 * Which workspaces may use which GitHub accounts (ADR 0042): the App's installations and the static
 * token are the installation's, and a workspace's members reach only the private repositories of the
 * accounts it was given. A table, workspaces down and accounts across; a click saves.
 */
function GitHubAccessCard({ status }: { status: GitHubStatus }) {
  const qc = useQueryClient()
  const connections = useQuery(gitConnectionsQuery)
  const accounts = githubAccounts(status, connections.data)
  const save = useMutation({
    mutationFn: ({ id, list }: { id: string; list: string[] }) => api.setWorkspaceGitHub(id, list),
    onSuccess: () => qc.invalidateQueries({ queryKey }),
  })
  if (accounts.length === 0 || !status.workspaces?.length) return null
  return (
    <Section
      title="Workspaces"
      info="Whose private repositories each workspace's members can list, build and deploy on every push. Public repositories work in every workspace. A click saves."
    >
      <div className="-mx-3 overflow-x-auto">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr>
              <th className="px-3 pb-1 text-caption font-normal text-fg-subtle">Workspace</th>
              {accounts.map((a) => (
                <th key={a.id} className="px-3 pb-1">
                  <span className="flex items-center gap-2 text-caption font-normal text-fg-muted">
                    <GitHubAccountMark account={a} px={22} />
                    <span className="truncate">{a.label}</span>
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {status.workspaces.map((w) => {
              const all = w.accounts.includes('*')
              const has = (id: string) => all || w.accounts.includes(id)
              const toggle = (id: string) => {
                const current = all ? accounts.map((x) => x.id) : w.accounts
                save.mutate({ id: w.id, list: current.includes(id) ? current.filter((x) => x !== id) : [...current, id] })
              }
              return (
                <tr key={w.id} className="transition-colors hover:bg-surface-2/60">
                  <td className="rounded-l-control px-3 py-1 text-body font-medium">{w.name}</td>
                  {accounts.map((a) => {
                    const on = has(a.id)
                    return (
                      <td key={a.id} className="px-3 py-1 last:rounded-r-control">
                        <button
                          type="button"
                          role="checkbox"
                          aria-checked={on}
                          aria-label={`${w.name} may use ${a.label}`}
                          disabled={save.isPending}
                          onClick={() => toggle(a.id)}
                          className="flex size-9 items-center justify-center rounded-control transition-colors hover:bg-surface-3"
                        >
                          <CheckboxMark checked={on} />
                        </button>
                      </td>
                    )
                  })}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </Section>
  )
}

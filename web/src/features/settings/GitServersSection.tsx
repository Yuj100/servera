import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { GitProviderMark } from '@/components/GitProviderMark'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { Choice } from '@/components/ui/Choice'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import type { GitConnection } from '@/lib/types'
import { GIT_PROVIDER_NAMES } from '@/lib/github'
import { gitConnectionsQuery, keys } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { Dot, Section, listClass } from '@/components/OldPane'

/**
 * GitLab, Gitea and Forgejo servers reached with an access token (ADR 0044), below GitHub's App:
 * a list, and one dialog to add a server. What each workspace may use is in the table below them.
 */
export function GitServersSection() {
  const connections = useQuery(gitConnectionsQuery)
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<GitConnection>()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: (c: GitConnection) => api.deleteGitConnection(c.id),
    onSuccess: async (_, c) => {
      setRemoving(undefined)
      await Promise.all([qc.invalidateQueries({ queryKey: keys.gitConnections }), qc.invalidateQueries({ queryKey: keys.github })])
      toast.success(`${c.name} removed`)
    },
  })
  const list = connections.data ?? []
  return (
    <Section
      title="Other Git servers"
      count={list.length || undefined}
      info="GitLab, Gitea and Forgejo, reached with an access token: private repositories, deploys on every push and commit statuses, as with GitHub."
      action={
        <Button size="sm" onClick={() => setAdding(true)}>
          Add Git Server
        </Button>
      }
    >
      {connections.isError && <ErrorState message={errorMessage(connections.error)} />}
      {connections.isSuccess && list.length === 0 && <p className="text-body text-fg-muted">None yet.</p>}
      {list.length > 0 && (
        <ul className={listClass}>
          {list.map((c) => (
            <li key={c.id} className="flex items-center gap-3.5 px-3 py-3 transition-colors hover:bg-surface-2/60">
              <GitProviderMark provider={c.flavor ?? c.kind} className="size-6 shrink-0" />
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium">{c.name}</p>
                <p className="truncate text-caption text-fg-muted">
                  {GIT_PROVIDER_NAMES[c.flavor ?? c.kind]} · as {c.account}
                  {c.insecure && ' · plain HTTP, on your network'}
                </p>
              </div>
              <span
                className="flex shrink-0 items-center gap-2 text-caption text-fg-muted"
                title={c.hookError ? `No webhook: ${c.hookError}. Give the token write access to deploy at once on every push.` : undefined}
              >
                {c.hookError ? 'Checks every 30 s' : 'Deploys on push'}
                <Dot tone={c.hookError ? 'warning' : 'success'} />
              </span>
              <Button size="sm" variant="ghost" onClick={() => setRemoving(c)}>
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      <DialogRoot open={adding} onOpenChange={setAdding}>
        {adding && (
          <DialogContent title="Add Git Server" description="Private repositories, deploys on every push and commit statuses, as with GitHub." size="lg">
            <AddGitServerForm
              onDone={async (c) => {
                await Promise.all([qc.invalidateQueries({ queryKey: keys.gitConnections }), qc.invalidateQueries({ queryKey: keys.github })])
                setAdding(false)
                toast.success(`${c.name} connected`)
              }}
              onCancel={() => setAdding(false)}
            />
          </DialogContent>
        )}
      </DialogRoot>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(undefined)}
        title={`Remove ${removing?.name}?`}
        description="Servera removes the webhooks it made there. Services building its private repositories cannot build again until a connection reaches them; what runs keeps running."
        confirmLabel="Remove"
        loading={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing)}
      />
    </Section>
  )
}

type Kind = 'gitlab' | 'gitea'

/** Where to make a token, and what it needs, on each kind of server. */
function tokenHelp(kind: Kind, base: string): { url?: string; text: string } {
  const b = base.trim().replace(/\/+$/, '')
  const valid = /^https?:\/\/[^/\s]+/.test(b)
  if (kind === 'gitlab') {
    return {
      url: valid ? `${b}/-/user_settings/personal_access_tokens?name=Servera&scopes=api,read_repository` : undefined,
      text: 'A personal, group or project access token with the api and read_repository scopes.',
    }
  }
  return {
    url: valid ? `${b}/user/settings/applications` : undefined,
    text: 'An access token with repository read and write, and user read. Write lets Servera add webhooks and commit statuses.',
  }
}

function AddGitServerForm({ onDone, onCancel }: { onDone: (c: GitConnection) => Promise<void>; onCancel: () => void }) {
  const { workspaces } = useWorkspace()
  const [kind, setKind] = useState<Kind>('gitlab')
  const [baseUrl, setBaseUrl] = useState('https://gitlab.com')
  const [token, setToken] = useState('')
  // Every workspace by default, so someone alone never has a step to take (ADR 0042).
  const [off, setOff] = useState<string[]>([])
  const create = useMutation({
    mutationFn: () => api.createGitConnection({ kind, baseUrl: baseUrl.trim(), token: token.trim(), workspaces: workspaces.map((w) => w.id).filter((id) => !off.includes(id)) }),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (c) => onDone(c),
  })
  const help = tokenHelp(kind, baseUrl)
  const http = /^http:\/\//i.test(baseUrl.trim())
  const choose = (k: Kind) => {
    setKind(k)
    // A known address follows the kind; one typed by hand stays.
    if (k === 'gitea' && baseUrl === 'https://gitlab.com') setBaseUrl('')
    if (k === 'gitlab' && baseUrl === '') setBaseUrl('https://gitlab.com')
  }
  const go = (e: FormEvent) => {
    e.preventDefault()
    if (baseUrl.trim() && token.trim()) create.mutate()
  }
  return (
    <form onSubmit={go} className="flex flex-col gap-5">
      <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label="Kind of server">
        <Choice on={kind === 'gitlab'} onSelect={() => choose('gitlab')} title="GitLab" text="gitlab.com, or your own GitLab." />
        <Choice on={kind === 'gitea'} onSelect={() => choose('gitea')} title="Gitea or Forgejo" text="Your own server, Codeberg included." />
      </div>
      <Field
        label="Address"
        htmlFor="git-base"
        hint={http ? 'Plain http:// works for a server on your own network only; the token travels unencrypted there.' : undefined}
      >
        <Input
          id="git-base"
          autoFocus={kind === 'gitea'}
          spellCheck={false}
          placeholder={kind === 'gitlab' ? 'https://gitlab.com' : 'https://git.example.com'}
          value={baseUrl}
          onChange={(e) => setBaseUrl(e.target.value)}
        />
      </Field>
      <Field
        label="Access token"
        htmlFor="git-token"
        hint={
          <span>
            {help.text}{' '}
            {help.url && (
              <a href={help.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-medium text-fg underline-offset-2 hover:underline">
                Create one <ExternalLink className="size-3" />
              </a>
            )}
          </span>
        }
      >
        <Input
          id="git-token"
          type="password"
          autoComplete="off"
          spellCheck={false}
          autoFocus={kind === 'gitlab'}
          value={token}
          onChange={(e) => setToken(e.target.value)}
        />
      </Field>
      {workspaces.length > 1 && (
        <div className="flex flex-col gap-2">
          <p className="text-body font-medium">Workspaces that may use it</p>
          <ul className="-mx-1 flex flex-col">
            {workspaces.map((w) => {
              const on = !off.includes(w.id)
              return (
                <li key={w.id}>
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={on}
                    onClick={() => setOff(on ? [...off, w.id] : off.filter((x) => x !== w.id))}
                    className="flex w-full items-center gap-3 rounded-control px-2.5 py-2 text-left text-body transition-colors hover:bg-surface-2/60"
                  >
                    <CheckboxMark checked={on} />
                    {w.name}
                  </button>
                </li>
              )
            })}
          </ul>
        </div>
      )}
      {create.error && <ErrorState message={errorMessage(create.error)} />}
      <DialogFooter>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!baseUrl.trim() || !token.trim()}>
          Connect
        </Button>
      </DialogFooter>
    </form>
  )
}

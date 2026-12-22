import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { PickList, Tick } from '@/components/ui/PickList'
import { Ext } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { gitConnectionsQuery, keys } from '@/lib/queries'
import { serverAddress, typedServer } from '@/lib/sources'
import type { GitConnection } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'

export type ServerKind = 'gitlab' | 'gitea' | 'forgejo'

/** What the token needs, and the page of that server where it is made. */
const TOKEN: Record<ServerKind, { needs: string; page: string; address: string; example: string }> = {
  gitlab: { needs: 'with the api and read_repository scopes', page: '/-/user_settings/personal_access_tokens?name=Servera&scopes=api,read_repository', address: 'https://gitlab.com', example: 'https://gitlab.com' },
  gitea: { needs: 'with repository read and write, and user read', page: '/user/settings/applications', address: '', example: 'https://git.example.com' },
  forgejo: { needs: 'with repository read and write, and user read', page: '/user/settings/applications', address: '', example: 'https://codeberg.org' },
}

/** A GitLab, Gitea or Forgejo server, reached with an access token (ADR 0044). */
export function ServerForm({ kind, onBack, onAdded }: { kind: ServerKind; onBack: () => void; onAdded: (c: GitConnection) => void }) {
  const qc = useQueryClient()
  const { workspaces } = useWorkspace()
  const token = TOKEN[kind]
  const [address, setAddress] = useState(token.address)
  const [secret, setSecret] = useState('')
  // Every workspace by default, so someone alone never has a step to take (ADR 0042).
  const [off, setOff] = useState<string[]>([])
  const base = typedServer(address)
  const create = useMutation({
    mutationFn: () => api.createGitConnection({ kind: kind === 'gitlab' ? 'gitlab' : 'gitea', baseUrl: base, token: secret.trim(), workspaces: workspaces.map((w) => w.id).filter((id) => !off.includes(id)) }),
    meta: { silent: true }, // shown in the form
    onSuccess: (c) => {
      qc.setQueryData(gitConnectionsQuery.queryKey, (list) => (list ? [...list, c] : list))
      void qc.invalidateQueries({ queryKey: keys.gitConnections })
      void qc.invalidateQueries({ queryKey: keys.github })
      onAdded(c)
    },
  })
  const http = base.startsWith('http://')
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field label="Address" htmlFor="git-base" hint={http ? 'Without HTTPS the token travels unprotected: only for a server on your own network.' : undefined}>
        <Input id="git-base" inputMode="url" spellCheck={false} autoCapitalize="none" autoComplete="off" placeholder={token.example} value={address} onChange={(e) => setAddress(e.target.value)} />
      </Field>
      <TokenField kind={kind} base={base} value={secret} onChange={setSecret} invalid={!!create.error} />
      {workspaces.length > 1 && (
        <Field label="Workspaces that may use it" className="-mb-2">
          <PickList label="Workspaces that may use it">
            {workspaces.map((w) => (
              <Tick key={w.id} title={w.name} on={!off.includes(w.id)} onChange={(on) => setOff(on ? off.filter((x) => x !== w.id) : [...off, w.id])} />
            ))}
          </PickList>
        </Field>
      )}
      {create.error && <ErrorState message={errorMessage(create.error)} />}
      <DialogFooter>
        <Button onClick={onBack}>Back</Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!base || !secret.trim()}>
          Connect
        </Button>
      </DialogFooter>
    </form>
  )
}

function TokenField({ kind, base, value, onChange, invalid }: { kind: ServerKind; /** The server's address, where the token is made. */ base: string; value: string; onChange: (v: string) => void; invalid: boolean }) {
  const { page, needs } = TOKEN[kind]
  return (
    <Field label="Access token" htmlFor="git-token" hint={<>{base ? <Ext href={base + page}>Create one</Ext> : 'Create one there'} {needs}.</>}>
      <Input id="git-token" type="password" autoComplete="off" spellCheck={false} value={value} aria-invalid={invalid} onChange={(e) => onChange(e.target.value)} />
    </Field>
  )
}

/** A new token for a server that is connected, since they expire: its webhooks and workspaces stay. */
export function ReplaceToken({ server, open, onOpenChange, onSaved }: { server: GitConnection; open: boolean; onOpenChange: (open: boolean) => void; onSaved: () => void }) {
  const qc = useQueryClient()
  const [secret, setSecret] = useState('')
  const replace = useMutation({
    mutationFn: () => api.replaceGitToken(server.id, secret.trim()),
    meta: { silent: true }, // shown in the form
    onSuccess: (c) => {
      qc.setQueryData(gitConnectionsQuery.queryKey, (list) => list?.map((x) => (x.id === c.id ? c : x)))
      void qc.invalidateQueries({ queryKey: keys.gitConnections })
      onOpenChange(false)
      onSaved()
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={<span className="break-words">Replace Token for {serverAddress(server.baseUrl)}</span>}>
        <form
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            replace.mutate()
          }}
        >
          <TokenField kind={server.flavor ?? server.kind} base={server.baseUrl} value={secret} onChange={setSecret} invalid={!!replace.error} />
          {replace.error && <ErrorState message={errorMessage(replace.error)} />}
          <DialogFooter>
            <Button onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" variant="primary" loading={replace.isPending} disabled={!secret.trim()}>
              Replace
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

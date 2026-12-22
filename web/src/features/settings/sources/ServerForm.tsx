import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogFooter } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { PickList, Tick } from '@/components/ui/PickList'
import { Ext } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { gitConnectionsQuery, keys } from '@/lib/queries'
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
  const base = address.trim().replace(/\/+$/, '')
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
  const http = /^http:\/\//i.test(base)
  const page = /^https?:\/\/[^/\s]+/i.test(base) ? base + token.page : undefined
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
      <Field label="Access Token" htmlFor="git-token" hint={<>{page ? <Ext href={page}>Create one</Ext> : 'Create one there'} {token.needs}.</>}>
        <Input id="git-token" type="password" autoComplete="off" spellCheck={false} value={secret} onChange={(e) => setSecret(e.target.value)} />
      </Field>
      {workspaces.length > 1 && (
        <Field label="Workspaces that may use it" className="-mb-2 gap-0.5">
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

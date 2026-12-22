import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { Ext } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { registriesQuery } from '@/lib/queries'
import type { ChannelProblem, RegistryCredential, UUID, Workspace } from '@/lib/types'
import { registryName, typedRegistry } from '@/lib/sources'

/** Where a registry's sign-in comes from, for the ones whose way is known. */
const SIGN_IN: Record<string, { user: string; token: string; hint: ReactNode }> = {
  'ghcr.io': {
    user: 'GitHub Username',
    token: 'Access Token',
    hint: (
      <>
        <Ext href="https://github.com/settings/tokens/new?scopes=read:packages&description=Servera">Create a classic one</Ext> with read:packages.
      </>
    ),
  },
  'docker.io': {
    user: 'Docker Hub Username',
    token: 'Access Token',
    hint: (
      <>
        <Ext href="https://app.docker.com/settings/personal-access-tokens">Create one</Ext> with read-only access.
      </>
    ),
  },
  'registry.gitlab.com': {
    user: 'Username',
    token: 'Deploy Token',
    hint: (
      <>
        <Ext href="https://docs.gitlab.com/user/project/deploy_tokens/">Create one</Ext> with read_registry. GitLab shows its username beside it.
      </>
    ),
  },
}

/**
 * The credentials for a registry's private images (ADR 0050), new or changed. Saving signs in there
 * first, so a wrong token is found here and not on a deploy; Save Anyway keeps it for a registry
 * that this server cannot reach.
 */
export function RegistryForm({
  workspace,
  host,
  registry,
  registries,
  backLabel,
  onBack,
  onSaved,
}: {
  workspace: Workspace
  /** The registry that was chosen; empty for one that is typed. */
  host: string
  /** The credentials being changed. */
  registry?: RegistryCredential
  registries: RegistryCredential[]
  backLabel: string
  onBack: () => void
  onSaved: (id: UUID) => void
}) {
  const qc = useQueryClient()
  // A second account on a registry is for one owner's images: that owner has to be named.
  const other = registry ? undefined : registries.find((r) => r.registry === host)
  const [typed, setTyped] = useState(other ? `${host}/` : host)
  const [username, setUsername] = useState(registry?.username ?? '')
  const [password, setPassword] = useState('')
  const [problem, setProblem] = useState<{ is: ChannelProblem; raw: string } | null>(null)
  const name = registry?.registry ?? typedRegistry(typed)
  const base = name.split('/')[0]
  const signIn = SIGN_IN[base]
  const edit = (set: (v: string) => void) => (e: { target: { value: string } }) => {
    set(e.target.value)
    setProblem(null)
  }
  const save = useMutation({
    mutationFn: (skipCheck: boolean) =>
      registry
        ? api.updateRegistry(workspace.id, registry.id, { username: username.trim(), password, skipCheck })
        : api.createRegistry(workspace.id, { registry: name, username: username.trim(), password, skipCheck }),
    meta: { silent: true }, // shown in the form
    onSuccess: (r) => {
      if (!r.registry) return setProblem({ is: r.problem ?? { summary: r.error ?? 'The sign-in failed' }, raw: r.error ?? '' })
      const saved = r.registry
      const query = registriesQuery(workspace.id).queryKey
      qc.setQueryData(query, (d) => (d ? { ...d, registries: registry ? d.registries.map((x) => (x.id === saved.id ? saved : x)) : [...d.registries, saved] } : d))
      void qc.invalidateQueries({ queryKey: query })
      onSaved(saved.id)
    },
    onError: (e) => setProblem({ is: { summary: errorMessage(e) }, raw: '' }),
  })
  const same = !!registry && username.trim() === registry.username && !password
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        // Nothing changed: nothing to sign in with again.
        if (same) onBack()
        else save.mutate(false)
      }}
    >
      {!registry && (!host || other) && (
        <Field
          label="Registry"
          htmlFor="rg-host"
          hint={other ? `${other.username} signs in there already. Add the owner this account is for, as in ${host}/acme.` : name.includes('/') ? `Used for images under ${name} only.` : 'Add an owner, as in registry.example.com/acme, for its images only.'}
        >
          <Input id="rg-host" spellCheck={false} autoCapitalize="none" autoComplete="off" placeholder="registry.example.com" value={typed} onChange={edit(setTyped)} />
        </Field>
      )}
      <Field label={signIn?.user ?? 'Username'} htmlFor="rg-user">
        <Input id="rg-user" spellCheck={false} autoCapitalize="none" autoComplete="off" value={username} onChange={edit(setUsername)} />
      </Field>
      <Field
        label={signIn?.token ?? 'Password or Token'}
        htmlFor="rg-token"
        hint={
          registry ? (
            <>
              Leave it empty to keep the saved one.{signIn && <> {signIn.hint}</>}
            </>
          ) : (
            signIn?.hint
          )
        }
      >
        <Input id="rg-token" type="password" autoComplete="new-password" placeholder={registry ? 'Unchanged' : undefined} value={password} onChange={edit(setPassword)} />
      </Field>
      {problem && <ProblemNote problem={problem.is} raw={problem.raw} />}
      <DialogFooter>
        <Button onClick={onBack}>{backLabel}</Button>
        {problem?.raw && (
          <Button disabled={save.isPending} onClick={() => save.mutate(true)}>
            Save Anyway
          </Button>
        )}
        <Button type="submit" variant="primary" loading={save.isPending} disabled={!name || name.endsWith('/') || (!!other && name === host) || !username.trim() || (!registry && !password)}>
          {registry ? 'Save' : 'Connect'}
        </Button>
      </DialogFooter>
    </form>
  )
}

export function ChangeRegistry({
  workspace,
  registry,
  registries,
  open,
  onOpenChange,
  onSaved,
}: {
  workspace: Workspace
  registry: RegistryCredential
  registries: RegistryCredential[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: (id: UUID) => void
}) {
  const close = () => onOpenChange(false)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={<span className="break-words">Change the credentials for {registryName(registry.registry)}</span>}>
        <RegistryForm
          workspace={workspace}
          host={registry.registry}
          registry={registry}
          registries={registries}
          backLabel="Cancel"
          onBack={close}
          onSaved={(id) => {
            close()
            onSaved(id)
          }}
        />
      </DialogContent>
    </DialogRoot>
  )
}

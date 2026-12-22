import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogFooter } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { PickList, Tick } from '@/components/ui/PickList'
import { api, errorMessage } from '@/lib/api'
import type { GitHubStatus } from '@/lib/types'
import { isPrivate, postManifest, rememberAccounts } from './github'

/**
 * The first account on GitHub: Servera gets an app of its own there (ADR 0042), which GitHub makes
 * from what this form says, and then asks which repositories it may read.
 */
export function GitHubForm({ status, onBack }: { status: GitHubStatus; onBack: () => void }) {
  const [org, setOrg] = useState('')
  const [shared, setShared] = useState(false)
  const create = useMutation({
    mutationFn: () => api.githubManifest(org.trim() || undefined, 'settings', shared),
    meta: { silent: true }, // shown in the form
    onSuccess: (m) => {
      rememberAccounts(status)
      postManifest(m.url, m.manifest)
    },
  })
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field label="Organization" htmlFor="gh-org" hint="Leave it empty for your own account.">
        <Input id="gh-org" spellCheck={false} autoCapitalize="none" autoComplete="off" placeholder="my-company" value={org} onChange={(e) => setOrg(e.target.value)} />
      </Field>
      <PickList label="Who can use the app">
        <Tick on={shared} onChange={setShared} title="Other accounts can install it too" note="For more than one organization or person" />
      </PickList>
      {!status.webhooks && (
        <p className="text-body text-fg-muted">GitHub cannot reach this Servera from the internet, so new commits are found within 30 seconds instead of at once.</p>
      )}
      {create.error && <ErrorState message={errorMessage(create.error)} />}
      <DialogFooter>
        <Button onClick={onBack}>Back</Button>
        <Button type="submit" variant="primary" loading={create.isPending || create.isSuccess}>
          Continue on GitHub
        </Button>
      </DialogFooter>
    </form>
  )
}

/**
 * Another account for the app there is already. GitHub installs a private app only on its owner's
 * account: it is made public there first, and once it is, the same button goes on.
 */
export function GitHubInstall({ status, installing, onInstall, onBack }: { status: GitHubStatus; installing: boolean; onInstall: () => void; onBack: () => void }) {
  return (
    <DialogFooter>
      <Button onClick={onBack}>Back</Button>
      {isPrivate(status) ? (
        <a href={status.app?.advancedUrl} target="_blank" rel="noreferrer" className="inline-flex rounded-full">
          <Button variant="primary" tabIndex={-1}>
            Open GitHub
          </Button>
        </a>
      ) : (
        <Button variant="primary" loading={installing} onClick={onInstall}>
          Continue on GitHub
        </Button>
      )}
    </DialogFooter>
  )
}

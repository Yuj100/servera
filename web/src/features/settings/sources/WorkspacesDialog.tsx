import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { PickList, Tick } from '@/components/ui/PickList'
import { api, errorMessage } from '@/lib/api'
import { githubQuery, keys } from '@/lib/queries'
import type { GitHubStatus } from '@/lib/types'
import { mayUse, withAccount } from '@/lib/sources'

type WorkspaceAccounts = NonNullable<GitHubStatus['workspaces']>[number]

/** Which workspaces may use an account's private repositories (ADR 0042). */
export function WorkspacesDialog({
  account,
  name,
  workspaces,
  every,
  open,
  onOpenChange,
}: {
  account: string
  name: string
  workspaces: WorkspaceAccounts[]
  /** Every account there is: a workspace that may use all of them keeps the others. */
  every: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const qc = useQueryClient()
  const [on, setOn] = useState(() => workspaces.filter((w) => mayUse(w.accounts, account)).map((w) => w.id))
  const changed = workspaces.filter((w) => on.includes(w.id) !== mayUse(w.accounts, account))
  const save = useMutation({
    mutationFn: async () => {
      for (const w of changed) await api.setWorkspaceGitHub(w.id, withAccount(w.accounts, every, account, on.includes(w.id)))
    },
    meta: { silent: true }, // shown in the dialog
    onSuccess: () => onOpenChange(false),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.github }),
  })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={<span className="break-words">Workspaces for {name}</span>} description="Its private repositories can be deployed in the workspaces you choose.">
        <form
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            if (changed.length === 0) return onOpenChange(false)
            // The list behind the dialog follows at once.
            void qc.cancelQueries({ queryKey: githubQuery.queryKey })
            save.mutate()
          }}
        >
          <PickList label="Workspaces">
            {workspaces.map((w) => (
              <Tick key={w.id} title={w.name} on={on.includes(w.id)} onChange={(yes) => setOn(yes ? [...on, w.id] : on.filter((x) => x !== w.id))} />
            ))}
          </PickList>
          {save.error && <ErrorState message={errorMessage(save.error)} />}
          <DialogFooter>
            <DialogCancel onClick={() => onOpenChange(false)} />
            <Button type="submit" variant="primary" loading={save.isPending}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

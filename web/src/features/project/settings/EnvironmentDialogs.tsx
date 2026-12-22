import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { sayDeleted, useWayBack } from '@/lib/deleted'
import { withViewTransition } from '@/lib/motion'
import { keys, useProjects } from '@/lib/queries'
import type { Environment, Project } from '@/lib/types'
import { whatStops } from './stops'
import { WithoutBackupDialog } from './WithoutBackupDialog'

interface Props {
  environment: Environment
  open: boolean
  onClose: () => void
}

export function RenameEnvironmentDialog({ environment, open, onClose, onRenamed }: Props & { onRenamed: (id: string) => void }) {
  const qc = useQueryClient()
  const [name, setName] = useState(environment.name)
  const rename = useMutation({
    mutationFn: async (to: string) => {
      await api.renameEnvironment(environment.projectId, environment.id, to)
      await qc.invalidateQueries({ queryKey: keys.project(environment.projectId), exact: true })
    },
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      onRenamed(environment.id)
      onClose()
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Rename ${environment.name}`}>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim() === environment.name) onClose()
            else if (name.trim()) rename.mutate(name.trim())
          }}
        >
          <Field label="Name" htmlFor="environment-name" error={rename.error && errorMessage(rename.error)}>
            <Input
              id="environment-name"
              maxLength={60}
              autoComplete="off"
              spellCheck={false}
              aria-invalid={rename.isError || undefined}
              value={name}
              onFocus={(e) => e.target.select()}
              onChange={(e) => {
                setName(e.target.value)
                rename.reset()
              }}
            />
          </Field>
          <DialogFooter>
            <Button onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={rename.isPending} disabled={!name.trim()}>
              Rename
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

/**
 * Deletes an environment, which can be put back for a week (ADR 0100). When a database cannot be backed
 * up first, nothing is deleted, and it asks once more. A preview does not come back: its data is a pull
 * request's, and is not backed up (ADR 0041).
 */
export function DeleteEnvironmentDialog({ environment, open, onClose }: Props) {
  const qc = useQueryClient()
  const { id, name, projectId, preview } = environment
  const projects = useProjects().data
  const back = useWayBack(name)
  const [notBackedUp, setNotBackedUp] = useState<string | null>(null)
  const del = useMutation({
    mutationFn: (skipFinalBackup: boolean) => api.deleteEnvironment(projectId, id, name, skipFinalBackup),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onError: (e) => setNotBackedUp(finalBackupFailure(e)),
    onSuccess: () => {
      onClose()
      // The row leaves in place before the list is fetched again.
      withViewTransition(() =>
        qc.setQueryData<{ project: Project; environments: Environment[] }>(keys.project(projectId), (d) => d && { ...d, environments: d.environments.filter((e) => e.id !== id) }),
      )
      if (!preview) sayDeleted(qc, environment)
      void qc.invalidateQueries({ queryKey: keys.project(projectId) })
    },
  })
  if (notBackedUp !== null) return <WithoutBackupDialog name={name} why={notBackedUp} open={open} onClose={onClose} loading={del.isPending} onConfirm={() => del.mutate(true)} />
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={preview ? `Delete the Preview of #${preview.number}?` : `Delete ${name}?`}
      description={
        preview
          ? 'It stops and its data goes, without a backup. The pull request gets a new one when it is reopened.'
          : whatStops(projects, projectId, id) + back.says
      }
      confirmLabel="Delete"
      confirmText={preview ? undefined : back.confirmText}
      danger
      loading={del.isPending}
      onConfirm={() => del.mutate(false)}
    >
      {del.error && <ErrorState message={errorMessage(del.error)} />}
    </ConfirmDialog>
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { sayDeleted, useWayBack } from '@/lib/deleted'
import { keys, useProjects } from '@/lib/queries'
import type { Project, ProjectListItem } from '@/lib/types'
import { whatStops } from './stops'

/**
 * Deletes a project, which can be put back for a week (ADR 0100). When a database cannot be backed up
 * first, nothing is deleted, and the dialog says why and offers to go on without that backup.
 */
export function DeleteProjectDialog({ project, open, onClose }: { project: Project; open: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const projects = useProjects().data
  const back = useWayBack(project.name)
  /** What the last backup failed with: the dialog is another question then. */
  const [notBackedUp, setNotBackedUp] = useState<string | null>(null)
  const del = useMutation({
    mutationFn: (skipFinalBackup: boolean) => api.deleteProject(project.id, project.name, skipFinalBackup),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onError: (e) => setNotBackedUp(finalBackupFailure(e)),
    onSuccess: () => {
      onClose()
      // Home opens without it, before the list is fetched again.
      qc.setQueryData<ProjectListItem[]>(keys.projects, (list) => list?.filter((p) => p.id !== project.id))
      void qc.invalidateQueries({ queryKey: keys.projects })
      sayDeleted(qc, project)
      void navigate({ to: '/' })
    },
  })
  if (notBackedUp !== null)
    return (
      <ConfirmDialog
        open={open}
        onOpenChange={(o) => !o && onClose()}
        warning
        title={`Delete ${project.name} Without a Backup?`}
        description={`Backing up one of its databases failed, so nothing was deleted yet. ${back.confirmText ? 'Deleted now, every change since its last backup is lost.' : back.says}`}
        confirmLabel="Delete Without Backup"
        danger
        loading={del.isPending}
        onConfirm={() => del.mutate(true)}
      >
        <ErrorDetails text={notBackedUp} />
      </ConfirmDialog>
    )
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={`Delete ${project.name}?`}
      description={whatStops(projects, project.id) + back.says}
      confirmLabel="Delete"
      confirmText={back.confirmText}
      danger
      loading={del.isPending}
      onConfirm={() => del.mutate(false)}
    >
      {del.error && <ErrorState message={errorMessage(del.error)} />}
    </ConfirmDialog>
  )
}

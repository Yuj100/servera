import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { RecentlyDeletedLink } from '@/features/deleted/RecentlyDeleted'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { sayDeleted, useWayBack } from '@/lib/deleted'
import { keys, useCanvas } from '@/lib/queries'
import type { CanvasService, Project } from '@/lib/types'
import { SectionHeader } from './SettingsPage'

/** Removing services one by one, or the whole project; and putting them back (ADR 0100). */
export function DangerSection({ project, environmentId }: { project: Project; environmentId: string }) {
  const canvas = useCanvas(project.id, environmentId)
  const [removing, setRemoving] = useState<CanvasService | null>(null)
  const [deleting, setDeleting] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  // When a database cannot be backed up first (it crashes on start, say), deleting stops and says
  // why; the person can then delete without that backup, knowingly.
  const [backupFailed, setBackupFailed] = useState<string | null>(null)
  const deleteProject = useMutation({
    mutationFn: (skipFinalBackup: boolean) => api.deleteProject(project.id, project.name, skipFinalBackup),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onError: (err) => setBackupFailed(finalBackupFailure(err)),
    onSuccess: () => {
      setDeleting(false)
      setBackupFailed(null)
      void qc.invalidateQueries({ queryKey: keys.projects })
      sayDeleted(qc, project)
      void navigate({ to: '/' })
    },
  })
  const services = canvas.data?.services ?? []
  const back = useWayBack(project.name)

  return (
    <>
      <SectionHeader title="Danger Zone" />
      <h2 className="mb-3 flex items-center gap-2 px-1 text-subtitle font-semibold">Services</h2>
      <ul className="divide-y divide-border overflow-hidden rounded-panel bg-surface-2/60">
        {services.map((s) => (
          <li key={s.service.id} className="flex min-h-[60px] items-center gap-3.5 px-5">
            <ServiceIcon service={s.service} source={s.config.source} />
            <span className="min-w-0 flex-1 truncate text-lead font-medium">{s.service.name}</span>
            <Button variant="destructive" size="sm" onClick={() => setRemoving(s)}>
              Delete
            </Button>
          </li>
        ))}
        {services.length === 0 && <li className="px-5 py-6 text-center text-body text-fg-muted">No services</li>}
      </ul>
      <RecentlyDeletedLink project={project.id} className="mt-3" />

      <h2 className="mt-10 mb-3 px-1 text-subtitle font-semibold">Project</h2>
      <div className="flex items-center gap-6 rounded-panel bg-danger-soft/30 p-5 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--danger)_25%,transparent)]">
        <p className="min-w-0 flex-1 text-lead">
          Delete <span className="font-semibold">{project.name}</span> with every service and its data in every environment.
        </p>
        <Button variant="destructive" onClick={() => setDeleting(true)}>
          Delete Project
        </Button>
      </div>

      <DeleteServiceDialog
        service={removing?.service ?? null}
        projectId={project.id}
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
      />
      <ConfirmDialog
        open={deleting}
        onOpenChange={(o) => {
          setDeleting(o)
          if (!o) {
            setBackupFailed(null)
            deleteProject.reset()
          }
        }}
        // After a failed final backup the dialog becomes another question.
        warning={backupFailed !== null}
        title={backupFailed ? 'A database couldn\'t be backed up' : `Delete ${project.name}?`}
        description={
          backupFailed ? (
            <>
              Nothing was deleted, and earlier backups are kept.
              <span className="mt-2 block font-medium text-fg">
                {back.confirmText ? "Deleting the project now loses every change since that database's last backup." : back.says}
              </span>
            </>
          ) : (
            `Running databases are backed up once more, then everything in it stops. ${back.says}`
          )
        }
        confirmLabel={backupFailed ? 'Delete Without Backup' : 'Delete Project'}
        confirmText={backupFailed ? undefined : back.confirmText}
        danger
        loading={deleteProject.isPending}
        onConfirm={() => deleteProject.mutate(backupFailed !== null)}
      >
        {backupFailed && <ErrorDetails text={backupFailed} />}
        {deleteProject.error && !backupFailed && (
          <p className="text-caption text-danger" role="alert">
            {errorMessage(deleteProject.error)}
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}

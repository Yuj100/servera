import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { sayDeleted, useWayBack } from '@/lib/deleted'
import { keys } from '@/lib/queries'
import type { Service } from '@/lib/types'

type Deleted = Pick<Service, 'id' | 'name' | 'kind'>

/**
 * Deletes a service, which can be put back for a week (ADR 0100). A database is backed up first;
 * when that backup fails, nothing is deleted, and the dialog says why and offers to go on without it.
 */
export function DeleteServiceDialog({
  service,
  projectId,
  open,
  onOpenChange,
  onDeleted,
}: {
  service: Deleted | null
  projectId: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onDeleted?: () => void
}) {
  const qc = useQueryClient()
  const [backupFailed, setBackupFailed] = useState<string | null>(null)
  const del = useMutation({
    mutationFn: ({ s, skipFinalBackup }: { s: Deleted; skipFinalBackup: boolean }) => api.deleteService(s.id, s.name, skipFinalBackup),
    meta: { silent: true }, // the dialog shows a failure itself
    onError: (err) => setBackupFailed(finalBackupFailure(err)),
    onSuccess: (_d, { s }) => {
      change(false)
      sayDeleted(qc, s)
      onDeleted?.()
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
      void qc.invalidateQueries({ queryKey: keys.projects })
    },
  })
  function change(o: boolean) {
    onOpenChange(o)
    if (!o) {
      setBackupFailed(null)
      del.reset()
    }
  }
  const isDatabase = service?.kind === 'database'
  const back = useWayBack(service?.name)

  // After a failed final backup the dialog becomes another question: delete anyway, knowing that
  // its volume is then the only copy of what is new.
  return backupFailed ? (
    <ConfirmDialog
      open={open}
      onOpenChange={change}
      warning
      title={`${service?.name} couldn't be backed up`}
      description={
        <>
          Nothing was deleted, and earlier backups are kept.
          <span className="mt-2 block font-medium text-fg">{back.confirmText ? 'Deleting it now loses every change since its last backup.' : back.says}</span>
        </>
      }
      confirmLabel="Delete Without Backup"
      danger
      loading={del.isPending}
      onConfirm={() => service && del.mutate({ s: service, skipFinalBackup: true })}
    >
      <ErrorDetails text={backupFailed} />
    </ConfirmDialog>
  ) : (
    <ConfirmDialog
      open={open}
      onOpenChange={change}
      title={`Delete ${service?.name}?`}
      description={`${isDatabase ? 'It is backed up once more, then stops' : 'It stops'} in every environment. ${back.says}`}
      confirmLabel="Delete"
      confirmText={back.confirmText}
      danger
      loading={del.isPending}
      onConfirm={() => service && del.mutate({ s: service, skipFinalBackup: false })}
    >
      {del.error && (
        <p className="text-caption text-danger" role="alert">
          {errorMessage(del.error)}
        </p>
      )}
    </ConfirmDialog>
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { expectDeleted, sayDeleted, useWayBack } from '@/lib/deleted'
import { keys } from '@/lib/queries'
import type { Service } from '@/lib/types'

type Deleted = Pick<Service, 'id' | 'name' | 'kind'>

/**
 * One plain question before a service is deleted, which can be put back for a week (ADR 0100). A
 * database is backed up first; when that fails nothing is deleted, and the dialog says why and asks
 * whether to go on without it.
 */
export function DeleteServiceDialog({
  service: asked,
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
  const [failed, setFailed] = useState<{ says: string; backup: string | null } | null>(null)
  const [service, setService] = useState(asked)
  const [wasOpen, setWasOpen] = useState(open)
  // It keeps its words while it leaves, and asked again it starts from the first question.
  if (asked && asked !== service) setService(asked)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setFailed(null)
  }
  const del = useMutation({
    mutationFn: ({ s, skipFinalBackup }: { s: Deleted; skipFinalBackup: boolean }) => api.deleteService(s.id, s.name, skipFinalBackup),
    meta: { silent: true }, // the dialog shows a failure itself
    onMutate: ({ s }) => expectDeleted(s.id),
    onError: (err, { s }) => {
      expectDeleted(s.id, false)
      setFailed({ says: errorMessage(err), backup: finalBackupFailure(err) })
    },
    onSuccess: (_d, { s }) => {
      onOpenChange(false)
      sayDeleted(qc, s)
      onDeleted?.()
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
      void qc.invalidateQueries({ queryKey: keys.projects })
    },
  })
  const back = useWayBack(service?.name)
  if (!service) return null

  const question = { open, onOpenChange, danger: true, loading: del.isPending }
  return failed?.backup ? (
    <ConfirmDialog
      {...question}
      warning
      title={`Delete ${service.name} Without a Backup?`}
      description={`Backing it up failed, so nothing was deleted yet. ${back.confirmText ? 'Deleted now, every change since its last backup is lost.' : back.says}`}
      confirmLabel="Delete Without Backup"
      onConfirm={() => del.mutate({ s: service, skipFinalBackup: true })}
    >
      <ErrorDetails text={failed.backup} />
    </ConfirmDialog>
  ) : (
    <ConfirmDialog
      {...question}
      title={`Delete ${service.name}?`}
      description={`${service.kind === 'database' ? 'It is backed up once more, then stops' : 'It stops'} in every environment. ${back.says}`}
      confirmLabel="Delete"
      confirmText={back.confirmText}
      onConfirm={() => del.mutate({ s: service, skipFinalBackup: false })}
    >
      {failed && <ErrorState message={failed.says} />}
    </ConfirmDialog>
  )
}

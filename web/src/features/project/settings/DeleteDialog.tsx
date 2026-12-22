import type { UseMutationResult } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { errorMessage, finalBackupFailure } from '@/lib/api'
import { useWayBack } from '@/lib/deleted'

/**
 * The question before a project or an environment is deleted. When a database in it cannot be backed up
 * first, nothing is deleted: the dialog says why, and asks whether to go on without that backup.
 */
export function DeleteDialog({
  name,
  title,
  description,
  confirmText,
  del,
  open,
  onClose,
}: {
  name: string
  title: string
  description: string
  confirmText?: string
  /** Deletes it; `true` goes on without a backup that fails. Its failure is said here. */
  del: UseMutationResult<void, Error, boolean>
  open: boolean
  onClose: () => void
}) {
  const back = useWayBack(name)
  /** What the last backup failed with: it is another question then. */
  const [notBackedUp, setNotBackedUp] = useState<string | null>(null)
  const question =
    notBackedUp === null
      ? { title, description, confirmText, confirmLabel: 'Delete' }
      : {
          warning: true,
          title: `Delete ${name} Without a Backup?`,
          description: `Backing up one of its databases failed, so nothing was deleted yet. ${back.confirmText ? 'Deleted now, every change since its last backup is lost.' : back.says}`,
          confirmLabel: 'Delete Without Backup',
        }
  return (
    <ConfirmDialog
      {...question}
      open={open}
      onOpenChange={(o) => !o && onClose()}
      danger
      loading={del.isPending}
      onConfirm={() => del.mutate(notBackedUp !== null, { onError: (e) => setNotBackedUp(finalBackupFailure(e)) })}
    >
      {notBackedUp !== null ? <ErrorDetails text={notBackedUp} /> : del.error && <ErrorState message={errorMessage(del.error)} />}
    </ConfirmDialog>
  )
}

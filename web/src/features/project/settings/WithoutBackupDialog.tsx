import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { useWayBack } from '@/lib/deleted'

/** The other question, once a database could not be backed up: nothing was deleted, and it says why. */
export function WithoutBackupDialog({ name, why, open, onClose, loading, onConfirm }: { name: string; why: string; open: boolean; onClose: () => void; loading: boolean; onConfirm: () => void }) {
  const back = useWayBack(name)
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      warning
      title={`Delete ${name} Without a Backup?`}
      description={`Backing up one of its databases failed, so nothing was deleted yet. ${back.confirmText ? 'Deleted now, every change since its last backup is lost.' : back.says}`}
      confirmLabel="Delete Without Backup"
      danger
      loading={loading}
      onConfirm={onConfirm}
    >
      <ErrorDetails text={why} />
    </ConfirmDialog>
  )
}

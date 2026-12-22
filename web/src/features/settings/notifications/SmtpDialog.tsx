import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { api } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import { keys } from '@/lib/queries'
import type { NotificationSettings } from '@/lib/types'
import { SmtpForm } from './SmtpForm'
import { stillSends } from './smtp'

/** The server that alerts and invitations by email go through: changed, or removed once no channel needs it. */
export function SmtpDialog({ open, onOpenChange, settings }: { open: boolean; onOpenChange: (open: boolean) => void; settings: NotificationSettings }) {
  const qc = useQueryClient()
  const { smtp } = settings
  const removing = useDialog()
  const [refused, setRefused] = useState('')
  const show = (o: boolean) => {
    setRefused('')
    onOpenChange(o)
  }
  const close = () => show(false)
  const remove = useMutation({
    mutationFn: api.deleteSMTP,
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: keys.notifications })
      removing.close()
    },
  })
  const askToRemove = () => {
    const why = stillSends(settings.channels)
    if (why) return setRefused(why)
    close()
    removing.show()
  }
  return (
    <>
      <DialogRoot open={open} onOpenChange={show}>
        <DialogContent title="Email Server">
          <SmtpForm
            smtp={smtp}
            backLabel="Cancel"
            onBack={close}
            onSaved={close}
            over={refused && <ErrorState message={refused} />}
            aside={
              smtp.configured && (
                <Button variant="destructive" onClick={askToRemove}>
                  Remove…
                </Button>
              )
            }
          />
        </DialogContent>
      </DialogRoot>
      <ConfirmDialog
        open={removing.open}
        onOpenChange={(o) => !o && removing.close()}
        title={`Remove ${smtp.host || 'Email Server'}?`}
        description="Servera forgets it and its password. Invitations are then links that you send yourself."
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  )
}

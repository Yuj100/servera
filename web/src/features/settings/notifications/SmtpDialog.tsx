import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import type { NotificationSettings } from '@/lib/types'
import { SmtpForm } from './SmtpForm'

/** The server that alerts and invitations by email go through. */
export function SmtpDialog({ open, onOpenChange, smtp, onSaved }: { open: boolean; onOpenChange: (open: boolean) => void; smtp: NotificationSettings['smtp']; onSaved: () => void }) {
  const close = () => onOpenChange(false)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Email server">
        <SmtpForm
          smtp={smtp}
          backLabel="Cancel"
          onBack={close}
          onSaved={() => {
            close()
            onSaved()
          }}
        />
      </DialogContent>
    </DialogRoot>
  )
}

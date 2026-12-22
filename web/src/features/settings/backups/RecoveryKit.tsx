import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { BackupOverview, BackupTarget } from '@/lib/types'
import { kitText } from './kit'

function download(text: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

/**
 * The recovery kit: one text file with the key that opens the copies elsewhere. It is saved once
 * somebody says that it is kept away from this server; downloading it is written in the activity log.
 */
export function RecoveryKitDialog({ open, onOpenChange, savedAt, target }: { open: boolean; onOpenChange: (open: boolean) => void; savedAt: string | undefined; target: BackupTarget | null }) {
  const qc = useQueryClient()
  const get = useMutation({
    mutationFn: api.recoveryKey,
    onSuccess: (key) => download(kitText({ key, target, host: window.location.host }), `servera-recovery-kit-${window.location.hostname}.txt`),
  })
  const saved = useMutation({
    mutationFn: api.markRecoveryKitSaved,
    onSuccess: ({ kitSavedAt }) => {
      qc.setQueryData<BackupOverview>(keys.backupOverview, (o) => o && { ...o, kitSavedAt })
      onOpenChange(false)
    },
  })
  const has = get.isSuccess
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Recovery Kit" description="Copies elsewhere are encrypted. If this server is lost, only the key in this file opens them: keep it in a password manager or printed, never only here.">
        <p className="mb-2.5 text-body leading-relaxed text-fg-muted">Servera’s own backup needs its secret key too. Read it on the server, and keep it with the file.</p>
        <CopyField value="grep SERVERA_SECRET_KEY /opt/servera/.env" label="Copy the command" />
        <DialogFooter>
          <Button variant={has || savedAt ? 'secondary' : 'primary'} loading={get.isPending} onClick={() => get.mutate()}>
            {has || savedAt ? 'Download Again' : 'Download'}
          </Button>
          {has && (
            <Button variant="primary" loading={saved.isPending} onClick={() => saved.mutate()}>
              I’ve Saved It
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

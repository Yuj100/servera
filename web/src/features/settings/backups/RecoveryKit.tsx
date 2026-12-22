import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Download, KeyRound } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { api } from '@/lib/api'
import { absoluteTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import { SettingRow } from '@/components/OldPane'

const DOCS = 'https://github.com/servera-build/servera/blob/main/docs/guides/backups.md'

/** The kit: everything needed to get backups back after losing the server, in one text file. */
function kitText(identity: string, recipient: string): string {
  const host = window.location.host
  return `SERVERA RECOVERY KIT
${host} · made ${new Date().toISOString().slice(0, 10)}

Keep this file somewhere that is not this server: a password manager, or printed.
Anyone who has it can read this installation's off-site backups.

1. Recovery key
   Decrypts the off-site backups (age).

${identity}

   Public key: ${recipient}

2. Servera's secret key
   SERVERA_SECRET_KEY in /opt/servera/.env on the server. Copy it next to this
   file: restoring Servera's own database on a new server needs it too.

3. Getting the backups back
   ${DOCS}
`
}

function download(text: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

/**
 * The recovery kit as one row: whether it was saved, and when; downloading it (the key's reveal is
 * audited), then saying it is kept somewhere off this server.
 */
export function RecoveryKit() {
  const qc = useQueryClient()
  const savedAt = useQuery({ queryKey: keys.backupOverview, queryFn: api.backupOverview }).data?.kitSavedAt
  const [downloaded, setDownloaded] = useState(false)
  const get = useMutation({
    mutationFn: api.recoveryKey,
    onSuccess: (k) => {
      download(kitText(k.identity, k.recipient), `servera-recovery-kit-${window.location.hostname}.txt`)
      setDownloaded(true)
    },
  })
  const saved = useMutation({
    mutationFn: api.markRecoveryKitSaved,
    onSuccess: () => {
      setDownloaded(false)
      void qc.invalidateQueries({ queryKey: keys.backupOverview })
    },
  })

  return (
    <SettingRow
      lead={<KeyRound className="size-5 shrink-0 text-fg-muted" />}
      title="Recovery kit"
      description={
        savedAt && !downloaded ? (
          <span className="flex items-center gap-1 text-success">
            <Check className="size-3.5" />
            Saved {absoluteTime(savedAt).split(',')[0]}. It decrypts the off-site copies.
          </span>
        ) : downloaded ? (
          'Keep it somewhere that is not this server, then confirm.'
        ) : (
          <span className="text-warning">Not saved yet: without it, the off-site copies cannot be read.</span>
        )
      }
    >
      {downloaded ? (
        <Button variant="primary" loading={saved.isPending} onClick={() => saved.mutate()}>
          I’ve Saved It
        </Button>
      ) : (
        <Button icon={<Download className="size-3.5" />} loading={get.isPending} onClick={() => get.mutate()}>
          {savedAt ? 'Download Again' : 'Download Kit'}
        </Button>
      )}
    </SettingRow>
  )
}

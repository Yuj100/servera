// What the recovery kit says: everything needed to get backups back once the server is gone.
import type { BackupTarget, RecoveryKey } from '@/lib/types'
import { describeTarget } from './providers'

const GUIDE = 'https://github.com/servera-build/servera/blob/main/docs/guides/disaster-recovery.md'

export function kitText({ key, target, host, now = new Date() }: { key: RecoveryKey; target: BackupTarget | null; host: string; now?: Date }): string {
  const place = target && describeTarget(target)
  return `SERVERA RECOVERY KIT
${host} · made ${now.toISOString().slice(0, 10)}

Keep this file somewhere that is not this server: a password manager, or printed.
Whoever has it can read the copies of this installation's backups.

1. The recovery key
   It opens the copies elsewhere (age).

${key.identity}

   Public key: ${key.recipient}

2. Where the copies are
   ${place ? [place.name, place.detail].filter(Boolean).join(', ') : 'Nowhere yet. Settings → Backups says where, once they go somewhere.'}

3. Servera's secret key
   SERVERA_SECRET_KEY in /opt/servera/.env on the server. Copy it next to this
   file: restoring Servera's own backup on a new server needs it too.

4. Getting everything back
   ${GUIDE}
`
}

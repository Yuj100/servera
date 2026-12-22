import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Download, History, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Group, Row, ShowMore } from '@/components/Pane'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { absoluteTime, bytes } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Backup, RecoveryInfo } from '@/lib/types'
import { reasonOf } from './reasons'
import type { Subject } from './useProtection'
import { FIRST, inSentence, isOwn, isRunning, moment, startOf, triggerWord } from './words'

const MORE = 20

/** The backups, newest first: when, and how big. One that is not simply there says why. */
export function List({
  subject,
  list,
  early,
  recovery,
  leading,
  admin,
  busy,
  onRestore,
  whyNot,
}: {
  subject: Subject
  list: readonly Backup[]
  /** When one was asked for that the server does not list yet. */
  early: number | null
  recovery: RecoveryInfo | undefined
  /** The top of the page tells the newest one's failure already. */
  leading: boolean
  admin: boolean
  busy: boolean
  onRestore?: (b: Backup) => void
  /** What keeps a backup from being put back now. */
  whyNot: (b: Backup) => string | undefined
}) {
  const [shown, setShown] = useState(FIRST)
  const [deleting, setDeleting] = useState<Backup | null>(null)
  const own = list.filter(isOwn)
  const left = own.length - shown
  const newest = own.find((b) => !isRunning(b))
  // Told apart only where some of them have a copy elsewhere.
  const copied = own.some((b) => b.offsiteStatus === 'uploaded' || b.offsiteStatus === 'failed')

  const download = useMutation({
    mutationFn: (b: Backup) => api.backupFile(b.id),
    meta: { silent: true },
    onSuccess: (url) => {
      const a = document.createElement('a')
      a.href = url
      a.download = ''
      a.click()
    },
    onError: (err) => toast.error('The backup was not downloaded', { description: reasonOf(errorMessage(err)) }),
  })

  if (own.length === 0 && !early) return null
  return (
    <Group>
      {early && <Row key="early" title={moment(new Date(early).toISOString())} value={<Making />} className="animate-fade-in" />}
      {own.slice(0, shown).map((b, i) => {
        const word = triggerWord(b)
        const running = isRunning(b)
        const failed = b.status === 'failed'
        // Its reason is told once: at the top of the page, or by a row above that failed for the same.
        const told = (leading && b === newest) || own.slice(0, i).some((a) => a.status === 'failed' && reasonOf(a.statusDetail) === reasonOf(b.statusDetail))
        const [note, tone] = noteOf(b, copied, told)
        return (
          <Row
            key={b.id}
            title={
              <>
                <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)}>
                  {moment(b.createdAt)}
                </time>
                {word && <span className="ml-2.5 font-normal text-fg-muted">{word}</span>}
              </>
            }
            note={note}
            tone={tone}
            value={running ? <Making /> : failed ? <span className="text-danger" title={reasonOf(b.statusDetail)}>Failed</span> : download.isPending && download.variables.id === b.id ? 'Preparing…' : bytes(b.sizeBytes)}
            menuLabel={`More for the backup from ${inSentence(b.createdAt)}`}
            menu={
              admin && !running ? (
                failed ? (
                  <MenuItem danger icon={<Trash2 />} onSelect={() => setDeleting(b)}>
                    Delete…
                  </MenuItem>
                ) : (
                  <>
                    {onRestore && (
                      <MenuItem icon={<History />} disabled={busy || !!whyNot(b)} hint={whyNot(b)} onSelect={() => onRestore(b)}>
                        Restore…
                      </MenuItem>
                    )}
                    <MenuItem icon={<Download />} onSelect={() => download.mutate(b)}>
                      Download
                    </MenuItem>
                    <MenuSeparator />
                    <MenuItem danger icon={<Trash2 />} onSelect={() => setDeleting(b)}>
                      Delete…
                    </MenuItem>
                  </>
                )
              ) : undefined
            }
          >
            {/* Its size stands in the column of the others'. */}
            {admin && running && <span aria-hidden className="-mr-2 w-8" />}
          </Row>
        )
      })}
      <ShowMore left={Math.min(left, MORE)} onPress={() => setShown((n) => n + MORE)} />
      <DeleteDialog subject={subject} backup={deleting} list={own} recovery={recovery} onClose={() => setDeleting(null)} />
    </Group>
  )
}

const Making = () => <span className="text-warning">Backing up…</span>

/** What is worth a second line: why it failed, what was not copied whole, and that it is only here. */
function noteOf(b: Backup, copied: boolean, told: boolean): [string?, ('danger' | 'warning')?] {
  if (b.status === 'failed') return told ? [] : [reasonOf(b.statusDetail), 'danger']
  if (b.status !== 'succeeded') return []
  if (b.statusDetail) return [b.statusDetail, 'warning']
  return copied && (b.offsiteStatus === 'none' || b.offsiteStatus === 'failed') ? ['On this server only'] : []
}

function DeleteDialog({ subject, backup, list, recovery, onClose }: { subject: Subject; backup: Backup | null; list: readonly Backup[]; recovery: RecoveryInfo | undefined; onClose: () => void }) {
  const qc = useQueryClient()
  // What it was about stays readable while the dialog closes.
  const [last, setLast] = useState(backup)
  if (backup && backup !== last) setLast(backup)
  const b = backup ?? last
  const remove = useMutation({
    mutationFn: (x: Backup) => api.deleteBackup(x.id),
    onSuccess: (_, x) => {
      qc.setQueryData<Backup[]>(keys.backups(subject.service.id, subject.envId), (all) => all?.filter((y) => y.id !== x.id))
      void qc.invalidateQueries({ queryKey: keys.recovery(subject.service.id, subject.envId) })
      onClose()
    },
  })
  if (!b) return null
  return (
    <ConfirmDialog
      open={!!backup}
      onOpenChange={(o) => !o && onClose()}
      title={`Delete the Backup from ${inSentence(b.createdAt)}?`}
      description={b.status === 'failed' ? 'It holds nothing: only its failure is forgotten.' : [whence(b, recovery), ...loses(b, list, recovery, subject.name)].join(' ')}
      confirmLabel="Delete"
      danger
      loading={remove.isPending}
      onConfirm={() => remove.mutate(b)}
    />
  )
}

/** Where it goes from; the storage of a copy may not be set any more. */
function whence(b: Backup, recovery: RecoveryInfo | undefined): string {
  if (b.offsiteStatus !== 'uploaded') return 'It cannot be put back.'
  if (recovery && !recovery.offsite) return 'It goes from this server and cannot be put back. Its copy stays in the storage that was removed.'
  return 'It goes from this server and from the storage elsewhere, and cannot be put back.'
}

/** What is lost with it, beyond the backup itself. */
function loses(b: Backup, list: readonly Backup[], recovery: RecoveryInfo | undefined, name: string): string[] {
  const rest = list.filter((x) => x.id !== b.id && x.status === 'succeeded')
  if (rest.length === 0) return [`No other backup of ${name} is good.`]
  // MySQL's log is replayed on a backup: without the oldest one, it starts at the next.
  const ended = (x: Backup) => Date.parse(x.finishedAt ?? x.createdAt)
  if (recovery?.binlog?.enabled && recovery.earliest && ended(b) === Date.parse(recovery.earliest)) {
    const next = rest.filter((x) => ended(x) > ended(b)).at(-1)
    if (next) return [`You can then go back to ${inSentence(startOf(next.finishedAt ?? next.createdAt))} at the earliest.`]
  }
  return []
}

import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select } from '@/components/ui/Input'
import { bytes, duration } from '@/lib/format'
import type { Backup, DatabaseEngine, RestoreDrill } from '@/lib/types'
import { addressProblem, reasonOf } from './reasons'
import { useRunTest, type Subject } from './useProtection'
import { counted, inSentence, isOwn, moment } from './words'

/** What is asked to be put back: a backup, or one still to be chosen. */
export interface Ask {
  backup: Backup
  /** It was not picked in the list: the dialog lets it be chosen. */
  choose?: boolean
}

/**
 * Restore, from a backup: over what is there, or, where point-in-time recovery reaches that far back,
 * into a new database beside it.
 */
export function BackupDialog({ ask, onClose, subject, list, from, onInPlace, onBeside }: { ask: Ask | null; onClose: () => void; subject: Subject; list: readonly Backup[]; from?: string; onInPlace: (b: Backup) => void; onBeside: (iso: string) => void }) {
  // What it was about stays readable while the dialog closes.
  const [last, setLast] = useState(ask)
  if (ask && ask !== last) setLast(ask)
  const a = ask ?? last
  if (!a) return null
  const close = (then?: () => void) => {
    onClose()
    then?.()
  }
  const beside = !!from && Date.parse(a.backup.createdAt) >= Date.parse(from)
  if (!a.choose && !beside) return <InPlace open={!!ask} subject={subject} backup={a.backup} onClose={onClose} onConfirm={() => close(() => onInPlace(a.backup))} />
  return (
    <DialogRoot open={!!ask} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={a.choose ? `Restore ${subject.name}` : `Restore ${subject.name} to ${inSentence(a.backup.createdAt)}`}>
        {a.choose ? (
          <FromList subject={subject} list={list} first={a.backup} onCancel={onClose} onRestore={(b) => close(() => onInPlace(b))} />
        ) : (
          <Where subject={subject} onCancel={onClose} onBeside={() => close(() => onBeside(new Date(Math.ceil(Date.parse(a.backup.createdAt) / 1000) * 1000).toISOString()))} onInPlace={() => close(() => onInPlace(a.backup))} />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** What putting a backup back does to what is there now. */
function consequence({ service, isVolume }: Subject): string {
  if (isVolume) return `Its files become what they were then, and ${service.name} stops meanwhile. What it holds now is backed up first.`
  const things = service.database?.engine === 'mongo' ? 'collections' : 'tables'
  return `Its ${things} become what they were then; ${things} made since stay. What it holds now is backed up first.`
}

function InPlace({ open, subject, backup, onClose, onConfirm }: { open: boolean; subject: Subject; backup: Backup; onClose: () => void; onConfirm: () => void }) {
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={`Restore ${subject.name} to ${inSentence(backup.createdAt)}?`}
      description={consequence(subject)}
      confirmLabel="Restore"
      danger
      onConfirm={onConfirm}
    />
  )
}

/** Which of two databases gets the data: a new one, or this one. */
function Where({ subject, onCancel, onBeside, onInPlace }: { subject: Subject; onCancel: () => void; onBeside: () => void; onInPlace: () => void }) {
  const [over, setOver] = useState(false)
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (over) onInPlace()
        else onBeside()
      }}
    >
      <div role="radiogroup" aria-label="Where to" className="flex flex-col gap-2">
        <Choice on={!over} onSelect={() => setOver(false)} title="Into a new database" text={`It stands beside this one. ${subject.name} itself is not changed.`} />
        <Choice on={over} onSelect={() => setOver(true)} disabled={!subject.running} title={`Over ${subject.name}`} text={subject.running ? consequence(subject) : 'Only while it runs.'} />
      </div>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant={over ? 'danger' : 'primary'}>
          Restore
        </Button>
      </DialogFooter>
    </form>
  )
}

/** For what can only go back to a backup: which one. */
function FromList({ subject, list, first, onCancel, onRestore }: { subject: Subject; list: readonly Backup[]; first: Backup; onCancel: () => void; onRestore: (b: Backup) => void }) {
  const good = list.filter((b) => isOwn(b) && b.status === 'succeeded')
  const [id, setId] = useState(first.id)
  const chosen = good.find((b) => b.id === id) ?? first
  const can = subject.running || subject.isVolume
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        onRestore(chosen)
      }}
    >
      <Field label="To the backup from" htmlFor="restore-from">
        <Select id="restore-from" value={chosen.id} onChange={(e) => setId(e.target.value)}>
          {good.map((b) => (
            <option key={b.id} value={b.id}>
              {moment(b.createdAt)} · {bytes(b.sizeBytes)}
            </option>
          ))}
        </Select>
      </Field>
      <p className="mt-4 text-body leading-relaxed text-fg-muted">{can ? consequence(subject) : `Start ${subject.name} first: a backup is put back into a database that runs.`}</p>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="danger" disabled={!can}>
          Restore
        </Button>
      </DialogFooter>
    </form>
  )
}

/** What the last test restores found, and one more now. */
export function TestsDialog({ open, onClose, subject, tests, member, possible }: { open: boolean; onClose: () => void; subject: Subject; tests: readonly RestoreDrill[] | undefined; member: boolean; /** There is a backup to test. */ possible: boolean }) {
  const run = useRunTest(subject)
  const [shown, setShown] = useState(5)
  const list = tests ?? []
  const testing = run.isPending || list[0]?.status === 'running'
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Test Restores" description="Restores the newest backup into a separate database, counts what is in it and throws it away.">
        {list.length > 0 && (
          <div className="pane divide-y divide-border overflow-hidden">
            {list.slice(0, shown).map((d) => (
              <Row
                key={d.id}
                title={moment(d.startedAt)}
                note={d.status === 'failed' ? reasonOf(d.detail) : undefined}
                tone={d.status === 'failed' ? 'danger' : undefined}
                value={
                  d.status === 'running' ? (
                    <span className="text-warning">Testing…</span>
                  ) : d.status === 'failed' ? (
                    <span className="text-danger">Failed</span>
                  ) : (
                    <>
                      {counted(d, subject.service.database?.engine) ?? 'Passed'}
                      <span className="max-sm:hidden">, {duration(d.durationMs)}</span>
                    </>
                  )
                }
              />
            ))}
            {list.length > shown && <ActionRow onPress={() => setShown((n) => n + 20)}>Show {Math.min(20, list.length - shown)} More</ActionRow>}
          </div>
        )}
        {member && (
          <DialogFooter>
            <Button variant="primary" loading={testing} disabled={!possible} onClick={() => run.mutate()}>
              Test Now
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** Where each engine's data comes from most often, as its address is written. */
const SOURCES: Record<DatabaseEngine, { address: string; railway: string }> = {
  postgres: { address: 'postgresql://user:password@host:5432/railway', railway: 'DATABASE_PUBLIC_URL' },
  mysql: { address: 'mysql://root:password@host:3306', railway: 'MYSQL_PUBLIC_URL' },
  mongo: { address: 'mongodb://user:password@host:27017', railway: 'MONGO_PUBLIC_URL' },
  redis: { address: 'redis://default:password@host:6379', railway: 'REDIS_PUBLIC_URL' },
}

/** Brings the data of a database that runs elsewhere into this one, in place of what it holds. */
export function ImportDialog({ open, onClose, subject, onImport }: { open: boolean; onClose: () => void; subject: Subject; onImport: (url: string) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Import Data" description={`Copies a database that runs elsewhere into ${subject.name}, in place of what it holds now. That is backed up first.`}>
        <ImportForm
          subject={subject}
          onCancel={onClose}
          onImport={(url) => {
            onClose()
            onImport(url)
          }}
        />
      </DialogContent>
    </DialogRoot>
  )
}

function ImportForm({ subject, onCancel, onImport }: { subject: Subject; onCancel: () => void; onImport: (url: string) => void }) {
  const [url, setUrl] = useState('')
  const [wrong, setWrong] = useState<string>()
  const engine = subject.service.database?.engine ?? 'postgres'
  const mariadb = subject.service.template === 'mariadb'
  const { address, railway } = SOURCES[engine]
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        const problem = addressProblem(url.trim(), engine, mariadb ? undefined : railway)
        setWrong(problem)
        if (!problem) onImport(url.trim())
      }}
    >
      <Field
        label="Its address"
        htmlFor="import-url"
        hint={!mariadb ? `On Railway it is the variable ${railway}. It is used once and not kept.` : 'It is used once and not kept.'}
        error={wrong}
      >
        <Input
          id="import-url"
          type="password"
          autoComplete="off"
          spellCheck={false}
          className="font-mono"
          placeholder={address}
          value={url}
          onChange={(e) => {
            setUrl(e.target.value)
            setWrong(undefined)
          }}
        />
      </Field>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="danger" disabled={!url.trim()}>
          Import
        </Button>
      </DialogFooter>
    </form>
  )
}

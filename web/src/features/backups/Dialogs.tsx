import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select } from '@/components/ui/Input'
import { bytes, duration } from '@/lib/format'
import type { Backup, DatabaseEngine, RestoreDrill } from '@/lib/types'
import { addressProblem, reasonOf } from './reasons'
import { useRunTest, type Subject } from './useProtection'
import { consequence, counted, isOwn, moment } from './words'

/**
 * Restore, for what can only go back to a backup: which one, over what is there now.
 */
export function BackupDialog({ backup, onClose, subject, list, onRestore }: { /** The one it opens with. */ backup: Backup | null; onClose: () => void; subject: Subject; list: readonly Backup[]; onRestore: (b: Backup) => void }) {
  // What it was about stays readable while the dialog closes.
  const [last, setLast] = useState(backup)
  if (backup && backup !== last) setLast(backup)
  const first = backup ?? last
  return (
    <DialogRoot open={!!backup} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Restore ${subject.name}`}>
        {first && (
          <FromList
            key={first.id}
            subject={subject}
            list={list}
            first={first}
            onCancel={onClose}
            onRestore={(b) => {
              onClose()
              onRestore(b)
            }}
          />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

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

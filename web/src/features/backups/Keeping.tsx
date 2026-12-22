import { useState } from 'react'
import { toast } from 'sonner'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { nextRun, presetOf, SCHEDULE_PRESETS, scheduleWords } from '@/lib/backupSchedule'
import { bytes, pluralize } from '@/lib/format'
import { useBackupTarget, useDatabaseAction, useIsAdmin } from '@/lib/queries'
import type { RecoveryInfo } from '@/lib/types'
import { describeTarget } from '../settings/backups/providers'
import { Setting } from './Quiet'
import type { Saving, Subject } from './useProtection'
import { ahead } from './words'

const days = (n: number) => pluralize(n, 'day')
/** The choices of a setting in days, with the one it has though it is none of them. */
const daysWith = (choices: number[], current: number) =>
  [...new Set([...choices, current])].filter((n) => n > 0).sort((a, b) => a - b).map((n) => [String(n), days(n)] as const)

/** How it is backed up: each of it one line, saved as it changes. */
export function Keeping({ subject, saving, recovery, recoveryError, member }: { subject: Subject; saving: Saving; recovery: RecoveryInfo | undefined; recoveryError: string | null; member: boolean }) {
  const { service, isVolume } = subject
  const { backup, save, saved } = saving
  const [writing, setWriting] = useState(false)
  const preset = presetOf(backup.schedule)
  const keep = backup.retentionDays ?? 14
  const test = backup.drillIntervalDays || 7
  const locked = !member
  return (
    <Group>
      <Setting
        title="Back up"
        value={preset}
        options={[...SCHEDULE_PRESETS.filter((p) => p.id !== 'off').map((p) => [p.id, scheduleWords(p.cron)] as const), ...(preset === 'custom' ? [['custom', scheduleWords(backup.schedule)] as const] : []), ['write', 'Custom…'], ['off', 'Never']]}
        onChange={(id) => {
          if (id === 'write') return setWriting(true)
          const next = SCHEDULE_PRESETS.find((p) => p.id === id)
          if (next) save('schedule', { schedule: next.cron || undefined })
        }}
        saved={saved('schedule')}
        locked={locked}
      />
      <Setting title="Keep for" value={String(keep)} options={daysWith([3, 7, 14, 30, 90], keep)} onChange={(v) => save('retentionDays', { retentionDays: Number(v) })} saved={saved('retentionDays')} locked={locked} />
      {isVolume && (
        <Setting
          title="While copying"
          value={backup.pause ? 'pause' : 'run'}
          options={[
            ['run', `${service.name} keeps running`],
            ['pause', `Pause ${service.name}`],
          ]}
          onChange={(v) => save('pause', { pause: v === 'pause' || undefined })}
          saved={saved('pause')}
          locked={locked}
        />
      )}
      {service.database?.pointInTimeRecovery && <PointInTime subject={subject} recovery={recovery} error={recoveryError} backup={backup} save={save} saved={saved('pitr') || saved('pitrDays')} locked={locked} />}
      {/* Only what is backed up by itself is tested by itself. */}
      {!isVolume && backup.schedule && (
        <Setting
          title="Test a restore"
          value={test < 0 ? 'off' : String(test)}
          options={[...daysWith([1, 7, 30], test).map(([id, label]) => [id, id === '1' ? 'Every day' : `Every ${label}`] as const), ['off', 'Never'] as const]}
          onChange={(v) => save('drillIntervalDays', { drillIntervalDays: v === 'off' ? -1 : Number(v) })}
          saved={saved('drillIntervalDays')}
          locked={locked}
        />
      )}
      <Elsewhere recovery={recovery} />
      <ScheduleDialog
        open={writing}
        current={backup.schedule ?? ''}
        onClose={() => setWriting(false)}
        onSave={(schedule) => {
          save('schedule', { schedule })
          setWriting(false)
        }}
      />
    </Group>
  )
}

/** How far back any second can be chosen. On or off waits for a deploy of Postgres; how far does not. */
function PointInTime({ subject, recovery, error, backup, save, saved, locked }: { subject: Subject; recovery: RecoveryInfo | undefined; error: string | null; backup: Subject['config']['backup']; save: Saving['save']; saved: boolean; locked: boolean }) {
  const { service, envId, name, markPending } = subject
  const [off, setOff] = useState(false)
  const enable = useDatabaseAction(service.id, envId, (r) => {
    markPending()
    toast.success(r.message)
  })
  const title = 'Point-in-time recovery'

  if (service.database?.engine === 'mysql') {
    // The binary log is always on in MySQL, and comes with a deploy in MariaDB. Its reach is what is kept.
    const on = recovery?.pitr
    const staged = !on && /--log-bin/.test(subject.config.deploy.startCommand ?? '')
    return (
      <Row
        title={title}
        note={error ?? (staged ? 'Turns on with the next deploy' : undefined)}
        tone={error ? 'danger' : 'change'}
        value={error || !recovery || (!on && !staged && service.template === 'mariadb' && !locked) ? undefined : on || staged ? 'As far as backups are kept' : 'Off'}
      >
        {!error && recovery && !on && !staged && service.template === 'mariadb' && !locked && (
          <Button size="sm" loading={enable.isPending} onClick={() => enable.mutate({ action: 'enable-binlog' })}>
            Turn On
          </Button>
        )}
      </Row>
    )
  }

  // A start command of one's own is left as it is, and so is one from before Servera kept the log.
  if (recovery?.pitrSetting && !recovery.pitr) {
    return <Row title={title} note="It does not archive its log. A new PostgreSQL does: import this data there." value="Not available" />
  }

  const on = backup.pitr !== false
  const reach = backup.pitrDays || 7
  const waits = recovery?.archiving !== undefined && recovery.archiving !== on
  const turn = (d: string) => {
    if (d === 'off') return setOff(true)
    const wasOff = !on
    save('pitrDays', { pitr: undefined, pitrDays: d === '7' ? undefined : Number(d) }, wasOff ? markPending : undefined)
  }
  return (
    <>
      <Setting
        title={title}
        value={on ? String(reach) : 'off'}
        options={[...daysWith([1, 3, 7, 14, 30], reach).map(([id, label]) => [id, id === '1' ? 'The last day' : `The last ${label}`] as const), ['off', 'Off'] as const]}
        onChange={turn}
        saved={saved}
        locked={locked}
        note={error ?? (waits ? `Turns ${on ? 'on' : 'off'} with the next deploy` : undefined)}
        tone={error ? 'danger' : 'change'}
      />
      <ConfirmDialog
        open={off}
        onOpenChange={setOff}
        title="Turn off point-in-time recovery?"
        description={`${name} can then only go back to its backups. With the next deploy it restarts, and its log${recovery?.walShipping?.archiveBytes ? ` (${bytes(recovery.walShipping.archiveBytes)})` : ''} is deleted.`}
        confirmLabel="Turn Off"
        danger
        onConfirm={() => {
          setOff(false)
          save('pitr', { pitr: false }, markPending)
        }}
      />
    </>
  )
}

/** Where a copy of every backup goes: one place for the whole installation, set by its admins. */
function Elsewhere({ recovery }: { recovery: RecoveryInfo | undefined }) {
  const admin = useIsAdmin()
  return admin ? <ElsewhereForAdmins /> : <Row title="Copies elsewhere" value={!recovery ? '' : recovery.offsite ? 'Every backup, encrypted' : 'None'} />
}

function ElsewhereForAdmins() {
  const target = useBackupTarget()
  const t = target.data?.target
  return (
    <Row
      title="Copies elsewhere"
      value={
        target.isError ? (
          'Cannot be read'
        ) : !target.data ? (
          ''
        ) : t ? (
          <>
            {describeTarget(t).name}
            <span className="max-sm:hidden">, encrypted</span>
          </>
        ) : (
          'None'
        )
      }
      to={{ to: '/settings/$pane', params: { pane: 'backups' } }}
    />
  )
}

/** Any schedule, as cron writes it, with the next times it means. */
function ScheduleDialog({ open, current, onClose, onSave }: { open: boolean; current: string; onClose: () => void; onSave: (cron: string) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Custom Schedule">
        <ScheduleForm current={current} onSave={onSave} onClose={onClose} />
      </DialogContent>
    </DialogRoot>
  )
}

function ScheduleForm({ current, onSave, onClose }: { current: string; onSave: (cron: string) => void; onClose: () => void }) {
  const [cron, setCron] = useState(current)
  const [now] = useState(() => Date.now())
  const first = nextRun(cron, now)
  const second = first && nextRun(cron, first)
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (first) onSave(cron.trim())
      }}
    >
      <Field
        label="Cron expression, in UTC"
        htmlFor="backup-cron"
        hint={first ? `Next ${ahead(first, now)}${second ? `, then ${ahead(second, now)}` : ''}, in your time` : 'Minute, hour, day, month, weekday: 30 2 * * 1 is Mondays at 02:30'}
      >
        <Input id="backup-cron" className="font-mono" autoComplete="off" spellCheck={false} placeholder="30 2 * * *" value={cron} onChange={(e) => setCron(e.target.value)} />
      </Field>
      <DialogFooter>
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!first}>
          Save
        </Button>
      </DialogFooter>
    </form>
  )
}

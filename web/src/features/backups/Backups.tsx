import { useNavigate } from '@tanstack/react-router'
import { Archive, DatabaseZap, FlaskConical, History } from 'lucide-react'
import { useState } from 'react'
import { Page } from '@/components/Page'
import { Dot, Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { SCHEDULE_PRESETS } from '@/lib/backupSchedule'
import { useIsAdmin } from '@/lib/queries'
import { BackupDialog, ImportDialog, TestsDialog, type Ask } from './Dialogs'
import { Head } from './Head'
import { Keeping } from './Keeping'
import { List } from './List'
import { MomentDialog } from './MomentDialog'
import { useDeployed, useMay, useProtection, useRunTest, useSaveBackup, type Subject } from './useProtection'
import { headline, isOwn, reach, sentence, when } from './words'

const DAILY = SCHEDULE_PRESETS[0].cron

/**
 * Backups, of a database or of a volume (experience.md): whether the data can be brought back and
 * from when, the backups, and how they are made. Trouble says itself first.
 */
export function Backups({ subject }: { subject: Subject }) {
  const { service, isVolume, running, name } = subject
  const may = useMay(subject.projectId)
  const installation = useIsAdmin()
  const navigate = useNavigate()
  const p = useProtection(subject)
  const saving = useSaveBackup(subject)
  const { save } = saving
  const test = useRunTest(subject)
  const { state, backups, recovery, take, busy, doing } = p
  const [open, setOpen] = useState<'moment' | 'tests' | 'import' | null>(null)
  const [ask, setAsk] = useState<Ask | null>(null)

  const supports = service.database
  const can = reach(state)
  const says = backups.data && (recovery.data || recovery.isError) ? headline(state) : undefined
  const deployed = useDeployed(subject, !!can.from && may.admin)

  const beside = !!can.from && !!supports?.pointInTimeRecovery
  const inPlace = isVolume || !!supports?.restore
  const restore = !may.admin ? undefined : beside ? () => setOpen('moment') : inPlace && can.good ? () => setAsk({ backup: can.good!, choose: true }) : undefined
  const testing = p.tests.data?.[0]?.status === 'running'

  // What mends the page leads; where all is well, bringing something back does.
  const trouble = says?.trouble?.id
  const lead = !says || says.busy || !may.member ? null : !can.from && !can.good ? (state.config.schedule ? 'backup' : 'daily') : trouble === 'backup' || trouble === 'base' || trouble === 'test' ? trouble : (trouble === 'copy' || trouble === 'log') && installation ? 'copy' : restore ? 'restore' : null
  const action = lead && {
    daily: (
      <Button variant="primary" loading={busy} disabled={!running} onClick={() => save('schedule', { schedule: DAILY, retentionDays: isVolume ? 7 : state.config.retentionDays }, take)}>
        Back Up Every Day
      </Button>
    ),
    backup: (
      <Button variant="primary" loading={busy} disabled={!running || !!doing} onClick={() => take()}>
        Back Up Now
      </Button>
    ),
    base: (
      <Button variant="primary" loading={busy} disabled={!running || !!doing} onClick={() => take('base')}>
        Try Again
      </Button>
    ),
    test: (
      <Button variant="primary" loading={testing || test.isPending} onClick={() => test.mutate()}>
        Test Again
      </Button>
    ),
    copy: (
      <Button variant="primary" onClick={() => void navigate({ to: '/settings/$pane', params: { pane: 'backups' } })}>
        Backup Settings
      </Button>
    ),
    restore: (
      <Button variant="primary" disabled={!!doing} onClick={restore}>
        Restore…
      </Button>
    ),
  }[lead]

  if (backups.isError && !backups.data) {
    return (
      <Page>
        <ErrorState message={sentence(errorMessage(backups.error))} onRetry={() => void backups.refetch()} />
      </Page>
    )
  }

  const stopped = running ? undefined : `${name} does not run`
  return (
    <Page>
      <Groups>
        <Head
          says={says}
          likely={isVolume ? 'short' : 'long'}
          onTests={() => setOpen('tests')}
          action={action}
          menu={
            says && may.member ? (
              <>
                {restore && lead !== 'restore' && (
                  <MenuItem icon={<History />} disabled={!!doing} onSelect={restore}>
                    Restore…
                  </MenuItem>
                )}
                {lead !== 'backup' && (
                  <MenuItem icon={<Archive />} disabled={!running || busy || !!doing} hint={stopped} onSelect={() => take()}>
                    Back Up Now
                  </MenuItem>
                )}
                {!isVolume && (
                  <MenuItem icon={<FlaskConical />} onSelect={() => setOpen('tests')}>
                    Test Restores…
                  </MenuItem>
                )}
                {may.admin && supports?.importFromUrl && (
                  <MenuItem icon={<DatabaseZap />} disabled={!running || !!doing} hint={stopped} onSelect={() => setOpen('import')}>
                    Import Data…
                  </MenuItem>
                )}
              </>
            ) : undefined
          }
        />
        {says && says.more.length > 0 && (
          <Group>
            {says.more.map((t) => (
              <Row key={t.id} lead={<Dot tone="danger" />} title={t.words} note={t.reason} tone="danger" value={t.since && <span className="max-sm:hidden">{when(t.since)}</span>} onPress={t.id === 'test' ? () => setOpen('tests') : undefined} />
            ))}
          </Group>
        )}
        {backups.data ? (
          <List subject={subject} list={state.list} early={p.early} recovery={recovery.data} leading={trouble === 'backup'} admin={may.admin} busy={!!doing || busy} onRestore={inPlace ? (b) => setAsk({ backup: b }) : undefined} whyNot={(b) => (isVolume || (beside && Date.parse(b.createdAt) >= Date.parse(can.from!)) ? undefined : stopped)} />
        ) : (
          <SkeletonRows rows={6} />
        )}
        <Keeping subject={subject} saving={saving} recovery={recovery.data} recoveryError={recovery.isError && !recovery.data ? sentence(errorMessage(recovery.error)) : null} member={may.member} />
      </Groups>
      <MomentDialog open={open === 'moment'} onClose={() => setOpen(null)} name={name} reach={can} list={state.list} deployed={deployed} onRestore={p.toMoment} />
      <BackupDialog ask={ask} onClose={() => setAsk(null)} subject={subject} list={state.list} from={beside ? can.from : undefined} onInPlace={p.toBackup} onBeside={p.toMoment} />
      <TestsDialog open={open === 'tests'} onClose={() => setOpen(null)} subject={subject} tests={p.tests.data} member={may.member} possible={state.list.some((b) => isOwn(b) && b.status === 'succeeded')} />
      <ImportDialog open={open === 'import'} onClose={() => setOpen(null)} subject={subject} onImport={p.fromUrl} />
    </Page>
  )
}

import { Fragment, useState, type ReactNode } from 'react'
import { Group } from '@/components/Pane'
import { settingLabel } from '@/lib/changes'
import { startText, typedStart } from '@/lib/startCommand'
import { checkAbsolute, checkUser } from './checks'
import { isSet, type SettingPath } from './config'
import { Advanced, FieldRow, NumberRow, SwitchRow, TextRow } from './fields'
import { HealthCheckRow } from './HealthCheck'
import { RestartRows } from './Restart'
import { ScheduleRow } from './Schedule'
import { notDeployed, useSave, useSettings, useWaiting } from './useSettings'

/** What it starts with. Arguments (ADR 0132) are shown as a shell would be given them, and an edited line is a start command. */
function StartRow() {
  const { config, deployed } = useSettings()
  const save = useSave()
  const waiting = useWaiting(['deploy.startCommand', 'deploy.startArgs'])
  return (
    <FieldRow
      id="deploy.startCommand"
      title={settingLabel('deploy.startCommand')}
      hint={config.deploy.startArgs?.length ? 'Runs as it is, with no shell around it. Once you change it, the image’s own /bin/sh runs it.' : undefined}
      waiting={waiting && notDeployed(deployed && startText(deployed.deploy))}
      value={startText(config.deploy)}
      onSave={(text) => save.mutateAsync((c) => ({ ...c, deploy: { ...c.deploy, ...typedStart(text, deployed?.deploy) } }))}
      placeholder="Automatic"
      mono
      long
    />
  )
}

/** How a deployment starts, takes over from the one before it, and what happens when it stops. */
export function Deploy() {
  const { ctx, config } = useSettings()
  // A schedule comes first, for it changes what the service is; decided when the pane opens, so that nothing moves.
  const [scheduled] = useState(() => isSet(config, 'deploy.cronSchedule'))
  const cron = isSet(config, 'deploy.cronSchedule')
  const fn = config.source.type === 'code'
  const serverless = fn && !!config.deploy.scale && !cron
  // A function has a launcher of its own, which runs its code as its own user; a request has no code.
  const own = !fn && config.source.type !== 'http'
  /** One that does nothing for this kind of service is only there to be taken away. */
  const rows = (list: Array<{ id: SettingPath; row: ReactNode; works?: boolean; brings?: SettingPath[] }>) =>
    list.map(({ works = true, brings = [], ...r }) => ({ ...r, works, brings, set: [r.id, ...brings].some((p) => isSet(config, p)) })).filter((r) => r.works || r.set)
  const drain = config.deploy.drainSeconds || 10
  return (
    <Group>
      {scheduled && <ScheduleRow />}
      {rows([
        { id: 'deploy.startCommand', brings: ['deploy.startArgs'], works: own, row: <StartRow /> },
        { id: 'deploy.preDeployCommand', works: own, row: <TextRow path="deploy.preDeployCommand" hint="Runs once in the new version before it starts, for migrations." placeholder="None" mono long /> },
        { id: 'deploy.healthcheckPath', brings: ['deploy.healthcheckCommand'], works: !cron, row: <HealthCheckRow /> },
      ]).map((r) => (
        <Fragment key={r.id}>{r.row}</Fragment>
      ))}
      <Advanced
        rows={rows([
          ...(scheduled ? [] : [{ id: 'deploy.cronSchedule' as const, row: <ScheduleRow /> }]),
          // Two versions never share a volume, so there is nothing to compare with.
          { id: 'deploy.pageCheck', works: !cron && !fn && ctx.node.volumes.length === 0, row: <SwitchRow path="deploy.pageCheck" hint="A new version whose pages break, or show a secret, is held back." /> },
          { id: 'deploy.restartPolicy', brings: ['deploy.maxRestarts'], works: !cron && !serverless, row: <RestartRows /> },
          { id: 'deploy.user', works: own, row: <TextRow path="deploy.user" hint="Whom the process runs as, in place of the image’s own user." placeholder="Automatic" check={checkUser} mono /> },
          { id: 'deploy.workingDir', works: own, row: <TextRow path="deploy.workingDir" hint="Where the command starts, in place of the image’s own directory." placeholder="Automatic" check={checkAbsolute} mono /> },
          { id: 'deploy.shmSizeMB', works: config.source.type !== 'http', row: <NumberRow path="deploy.shmSizeMB" hint="The size of /dev/shm. A browser like Chromium needs more than others." placeholder="64" unit="MB" min={1} max={16384} /> },
          { id: 'deploy.overlapSeconds', works: !cron, row: <NumberRow path="deploy.overlapSeconds" hint="How long the previous deployment keeps running once the new one has the traffic." placeholder={String(drain)} unit="s" min={0} max={3600} /> },
          { id: 'deploy.drainSeconds', works: !cron, row: <NumberRow path="deploy.drainSeconds" hint="How long a replica that is stopped has to finish its work, from SIGTERM to SIGKILL." placeholder="10" unit="s" min={10} max={3600} /> },
        ])}
      />
    </Group>
  )
}

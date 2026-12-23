import { Fragment, useState, type ReactNode } from 'react'
import { Group } from '@/components/Pane'
import { checkAbsolute, checkUser } from './checks'
import { isSet, type SettingPath } from './config'
import { Advanced, NumberRow, SwitchRow, TextRow } from './fields'
import { HealthCheckRow } from './HealthCheck'
import { RestartRows } from './Restart'
import { ScheduleRow } from './Schedule'
import { useSettings } from './useSettings'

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
        { id: 'deploy.startCommand', works: own, row: <TextRow path="deploy.startCommand" placeholder="Automatic" mono long /> },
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

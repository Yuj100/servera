import { useQuery } from '@tanstack/react-query'
import type { LinkProps } from '@tanstack/react-router'
import { GitProviderMark } from '@/components/GitProviderMark'
import { Group } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { errorMessage } from '@/lib/api'
import { repoLabel, repoProvider } from '@/lib/github'
import { functionRuntimesQuery } from '@/lib/queries'
import { withValue } from './config'
import { ChoiceRow, SettingRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

/** "1.3.0" of "1.3.0-2": the runtime's own version, without the number of Servera's build of it. */
const version = (v: string | undefined) => (v ?? '').replace(/-\d+$/, '')

/** A function's source (ADR 0067): what runs it and when. Its files are in Code, or in a repository. */
export function FunctionSource() {
  const { config } = useSettings()
  return (
    <Group>
      <RuntimeRow />
      <RunsRow />
      {config.source.repo && (
        <SettingRow
          id="source.repo"
          title="Repository"
          hint="Its files are changed there: a push deploys them."
          value={
            <span className="flex items-center gap-2">
              <GitProviderMark provider={repoProvider(config.source.repo)} className="size-4" />
              <span className="truncate">{[repoLabel(config.source.repo), config.source.rootDir, config.source.branch].filter(Boolean).join(' · ')}</span>
            </span>
          }
        />
      )}
    </Group>
  )
}

function RuntimeRow() {
  const { config, canEdit } = useSettings()
  const save = useSave()
  const { data } = useQuery(functionRuntimesQuery)
  const { runtime, runtimeVersion } = config.source
  const rt = data?.find((r) => r.key === runtime)
  return (
    <SettingRow
      id="source.runtimeVersion"
      title="Runtime"
      waiting={useWaiting(['source.runtimeVersion'])}
      problem={save.error ? errorMessage(save.error) : undefined}
      value={`${rt?.name ?? runtime} ${version(runtimeVersion)}`}
    >
      {canEdit && rt && runtimeVersion && rt.version !== runtimeVersion && (
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate((c) => withValue(c, 'source.runtimeVersion', rt.version))}>
          Use {version(rt.version)}
        </Button>
      )}
    </SettingRow>
  )
}

const schedule = { to: '.', search: (prev) => ({ ...prev, section: 'deploy', target: 'deploy.cronSchedule' }), replace: true } as LinkProps

function RunsRow() {
  const { config } = useSettings()
  const save = useSave()
  const waiting = useWaiting(['source.mode'])
  if (config.deploy.cronSchedule) return <SettingRow id="source.mode" title="Runs" value="On a schedule" to={schedule} />
  return (
    <ChoiceRow
      id="source.mode"
      title="Runs"
      waiting={waiting}
      problem={save.error ? errorMessage(save.error) : undefined}
      value={config.source.mode || 'http'}
      options={[
        { value: 'http', label: 'On requests', hint: 'Answers HTTP requests.' },
        { value: 'worker', label: 'Always', hint: 'Starts once and keeps running, as a worker.' },
      ]}
      onPick={(mode) => save.mutate((c) => withValue(c, 'source.mode', mode))}
    />
  )
}

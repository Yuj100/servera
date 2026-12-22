import { errorMessage } from '@/lib/api'
import type { RestartPolicy } from '@/lib/types'
import { withValue } from './config'
import { ChoiceRow, NumberRow, type Option } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

const POLICIES: Array<Option<RestartPolicy>> = [
  { value: 'on-failure', label: 'On failure', hint: 'Starts again when it exits with an error.' },
  { value: 'always', label: 'Always', hint: 'Starts again whenever it stops.' },
  { value: 'never', label: 'Never', hint: 'Stays stopped.' },
]

/** What happens when it stops by itself, and how often. */
export function RestartRows() {
  const { config } = useSettings()
  const save = useSave()
  const policy = config.deploy.restartPolicy || 'on-failure'
  return (
    <>
      <ChoiceRow
        id="deploy.restartPolicy"
        title="Restart policy"
        waiting={useWaiting(['deploy.restartPolicy'])}
        problem={save.error ? errorMessage(save.error) : undefined}
        value={policy}
        options={POLICIES}
        onPick={(v) => save.mutate((c) => withValue(c, 'deploy.restartPolicy', v))}
      />
      {policy === 'on-failure' && <NumberRow path="deploy.maxRestarts" hint="After so many it stays stopped." placeholder="10" min={1} max={1000} />}
    </>
  )
}

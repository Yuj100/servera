import { useState } from 'react'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { Segmented } from '@/components/ui/Tabs'
import type { ServiceConfig } from '@/lib/types'
import { checkHTTPPath, wholeNumber } from './checks'
import { CommandInput } from './CommandInput'
import { DialogForm, NumberField, SwitchField } from './DialogForm'
import { SettingRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

const KINDS = [
  { value: 'automatic', label: 'Automatic' },
  { value: 'path', label: 'HTTP Path' },
  { value: 'command', label: 'Command' },
] as const
type Kind = (typeof KINDS)[number]['value']

const kindOf = ({ healthcheckPath, healthcheckCommand }: ServiceConfig['deploy']): Kind => (healthcheckCommand ? 'command' : healthcheckPath ? 'path' : 'automatic')

/** How a deployment shows that it is ready for the traffic, and that it still answers (ADR 0052). */
export function HealthCheckRow() {
  const { config, canEdit } = useSettings()
  const [open, setOpen] = useState(false)
  const check = config.deploy.healthcheckCommand || config.deploy.healthcheckPath
  return (
    <>
      <SettingRow
        id="deploy.healthcheckPath"
        title="Health check"
        waiting={useWaiting(['deploy.healthcheckPath', 'deploy.healthcheckCommand', 'deploy.healthcheckTimeout', 'deploy.liveness'])}
        value={check ? <span className="font-mono text-caption">{check}</span> : 'Automatic'}
        onPress={canEdit || check ? () => setOpen(true) : undefined}
      />
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Health Check" description="A new deployment gets the traffic once it passes.">
          <HealthCheckForm onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

const checkTimeout = wholeNumber(1, 3600)

function HealthCheckForm({ onDone }: { onDone: () => void }) {
  const { deploy } = useSettings().config
  const save = useSave()
  const [kind, setKind] = useState(kindOf(deploy))
  const [path, setPath] = useState(deploy.healthcheckPath || '/health')
  const [command, setCommand] = useState(deploy.healthcheckCommand ?? '')
  const [timeout, setTimeout] = useState(String(deploy.healthcheckTimeout || ''))
  const [liveness, setLiveness] = useState(!!deploy.liveness)
  const wrong = path.trim() ? checkHTTPPath(path.trim()) : undefined
  return (
    <DialogForm
      disabled={!!checkTimeout(timeout) || (kind === 'path' && (!path.trim() || !!wrong)) || (kind === 'command' && !command.trim())}
      onDone={onDone}
      onSubmit={() =>
        save.mutateAsync((c) => ({
          ...c,
          deploy: {
            ...c.deploy,
            healthcheckPath: kind === 'path' ? path.trim() : '',
            healthcheckCommand: kind === 'command' ? command.trim().replace(/\s*\n\s*/g, ' ') : '',
            healthcheckTimeout: timeout ? Number(timeout) : undefined,
            liveness: kind !== 'automatic' && liveness,
          },
        }))
      }
    >
      <Segmented label="Kind of check" value={kind} onChange={setKind} options={KINDS} className="self-start" />
      {kind === 'automatic' && <p className="text-body text-fg-muted">It passes when its port accepts connections. A service without a domain passes once it has run for 5 seconds.</p>}
      {kind === 'path' && (
        <Field label="Path" htmlFor="health-path" hint="It passes when it answers with a 2xx or a redirect within 5 seconds." error={wrong}>
          <Input
            id="health-path"
            autoFocus
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="none"
            className="font-mono"
            value={path}
            aria-invalid={!!wrong || undefined}
            onChange={(e) => setPath(e.target.value)}
          />
        </Field>
      )}
      {kind === 'command' && (
        <Field label="Command" htmlFor="health-command" hint="Runs in the container. It passes when it exits with 0 within 10 seconds.">
          <CommandInput id="health-command" autoFocus className="font-mono" placeholder="curl -fsS localhost:3000/health" value={command} onChange={(e) => setCommand(e.target.value)} />
        </Field>
      )}
      <NumberField label="Give up after" value={timeout} onChange={setTimeout} check={checkTimeout} unit="s" placeholder="300" />
      {kind !== 'automatic' && (
        <SwitchField
          label="Keep checking"
          hint={
            deploy.restartPolicy === 'never'
              ? 'Every 20 seconds. A replica that fails 3 times in a row is marked unresponsive, and an alert goes out.'
              : 'Every 20 seconds. A replica that fails 3 times in a row is restarted.'
          }
          checked={liveness}
          onChange={setLiveness}
        />
      )}
    </DialogForm>
  )
}

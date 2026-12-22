import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Switch } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { wholeNumber, type Check } from './checks'
import { withValue } from './config'
import { DialogForm, NumberField } from './DialogForm'
import { SettingRow } from './fields'
import { instances, type ScaleConfig } from './instances'
import { notDeployed, useSave, useSettings, useWaiting } from './useSettings'

/** A function that runs only while someone calls it, and how many of it (ADR 0067). */
export function ScaleToZeroRows() {
  const { config, deployed, canEdit } = useSettings()
  const save = useSave()
  const [open, setOpen] = useState(false)
  const waits = !!useWaiting(['deploy.scale'])
  const scale = config.deploy.scale
  const before = deployed?.deploy.scale
  const turned = !!scale !== !!before
  const had = before && instances(before)
  return (
    <>
      <SettingRow
        id="deploy.scale"
        title="Scale to zero"
        hint="An instance starts with a request and stops when nobody calls it. Otherwise it runs all the time."
        waiting={waits && turned ? notDeployed(before ? 'on' : 'off') : undefined}
        problem={save.error ? errorMessage(save.error) : undefined}
        value={canEdit ? undefined : scale ? 'On' : 'Off'}
      >
        {canEdit && <Switch label="Scale to zero" checked={!!scale} onChange={(on) => save.mutate((c) => withValue(c, 'deploy.scale', on ? { minInstances: 0 } : undefined))} />}
      </SettingRow>
      {scale && (
        <SettingRow
          id="deploy.scale.maxInstances"
          title="Instances"
          waiting={waits && !turned ? notDeployed(had === instances(scale) ? undefined : had?.toLowerCase()) : undefined}
          value={instances(scale)}
          onPress={() => setOpen(true)}
        />
      )}
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Instances" description="Another one starts when each that runs has as many requests as it takes.">
          <InstancesForm scale={scale} onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

/** How many, which is what was asked; and how each of them behaves, which few ever change. */
const FIELDS: Array<{ key: keyof ScaleConfig; label: string; placeholder: string; unit?: string; check: Check }> = [
  { key: 'minInstances', label: 'Always running', placeholder: '0', check: wholeNumber(0, 10) },
  { key: 'maxInstances', label: 'At most', placeholder: '3', check: wholeNumber(1, 10) },
  { key: 'concurrency', label: 'Requests per instance', placeholder: '50', check: wholeNumber(1, 1000) },
  { key: 'timeoutSeconds', label: 'Request timeout', placeholder: '60', unit: 's', check: wholeNumber(1, 900) },
  // -1 is never.
  { key: 'pauseAfterSeconds', label: 'Pause after', placeholder: '60', unit: 's', check: (text) => (/^never$/i.test(text) ? undefined : wholeNumber(1, 86_400)(text)) },
  { key: 'stopAfterSeconds', label: 'Stop after', placeholder: '900', unit: 's', check: wholeNumber(1, 604_800) },
]

/** As many of them are asked at once. */
const ASKED = 2

function InstancesForm({ scale, onDone }: { scale: ScaleConfig | undefined; onDone: () => void }) {
  const save = useSave()
  const [text, setText] = useState(() => Object.fromEntries(FIELDS.map(({ key }) => [key, scale?.[key] === -1 ? 'Never' : String(scale?.[key] || '')])) as Record<keyof ScaleConfig, string>)
  const [more, setMore] = useState(() => FIELDS.slice(ASKED).some(({ key }) => scale?.[key]))
  const least = Number(text.minInstances || 0)
  const most = Number(text.maxInstances || Math.max(3, least))
  const checks: Partial<Record<keyof ScaleConfig, Check>> = {
    maxInstances: (t) => wholeNumber(1, 10)(t) ?? (most < least ? 'Fewer than always run.' : undefined),
  }
  const number = (key: keyof ScaleConfig) => (text[key] === '' ? undefined : /^never$/i.test(text[key]) ? -1 : Number(text[key]))
  return (
    <DialogForm
      wrong={FIELDS.some((f) => (checks[f.key] ?? f.check)(text[f.key]))}
      onDone={onDone}
      onSubmit={() =>
        save.mutateAsync((c) =>
          withValue(c, 'deploy.scale', {
            minInstances: least,
            maxInstances: number('maxInstances'),
            concurrency: number('concurrency'),
            timeoutSeconds: number('timeoutSeconds'),
            pauseAfterSeconds: number('pauseAfterSeconds'),
            stopAfterSeconds: number('stopAfterSeconds'),
          }),
        )
      }
    >
      <div className="grid grid-cols-2 items-start gap-x-3 gap-y-5">
        {FIELDS.slice(0, more ? undefined : ASKED).map((f) => (
          <NumberField
            key={f.key}
            label={f.label}
            value={text[f.key]}
            onChange={(t) => setText({ ...text, [f.key]: t })}
            kind={f.key === 'pauseAfterSeconds' ? 'word' : 'whole'}
            check={checks[f.key] ?? f.check}
            unit={f.unit}
            placeholder={f.placeholder}
          />
        ))}
      </div>
      {more ? (
        <p className="-mt-2 text-caption text-fg-muted">A paused instance keeps its memory and answers at once, a stopped one starts anew. “Never” keeps one from pausing.</p>
      ) : (
        <button type="button" onClick={() => setMore(true)} className="-my-1 flex items-center gap-1.5 self-start rounded-xs py-1 text-body font-medium text-fg-muted transition-colors hover:text-fg">
          Advanced
          <ChevronDown aria-hidden className="size-4 text-fg-subtle" />
        </button>
      )}
    </DialogForm>
  )
}

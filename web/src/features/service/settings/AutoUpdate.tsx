import { useState } from 'react'
import { UpdateWindowFields } from '@/components/UpdateWindowFields'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Switch } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import type { UpdateWindow } from '@/lib/types'
import { DEFAULT_WINDOW, describeWindow } from '@/lib/updateWindow'
import { withValue } from './config'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { useSave, useSettings } from './useSettings'

/**
 * Update automatically (ADR 0053): a newer image of the tag is taken by itself inside a window. It
 * is the server's own setting, so it applies when it is saved and never waits for a deploy.
 */
export function AutoUpdateRows() {
  const { config, canEdit } = useSettings()
  const save = useSave()
  const [open, setOpen] = useState(false)
  const at = config.source.autoUpdate
  return (
    <>
      <SettingRow
        id="source.autoUpdate"
        title="Update automatically"
        hint="Deploys a newer image of the tag by itself."
        value={canEdit ? undefined : at ? 'On' : 'Off'}
        problem={save.error ? errorMessage(save.error) : undefined}
      >
        {canEdit && (
          <Switch label="Update automatically" checked={!!at} onChange={(on) => save.mutate((c) => withValue(c, 'source.autoUpdate', on ? DEFAULT_WINDOW : undefined))} />
        )}
      </SettingRow>
      {at && <SettingRow id="updateWindow" title="Update window" value={<WindowText at={at} />} onPress={canEdit ? () => setOpen(true) : undefined} />}
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Update Window" description="A newer image is deployed in this window, once. If that fails, the service keeps the image it has.">
          <WindowForm onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

/** The hours stay together where it takes two lines. */
function WindowText({ at }: { at: UpdateWindow }) {
  const text = describeWindow(at)
  const hours = text.search(/\d/)
  if (hours < 0) return text
  return (
    <>
      {text.slice(0, hours)}
      <span className="whitespace-nowrap">{text.slice(hours)}</span>
    </>
  )
}

function WindowForm({ onDone }: { onDone: () => void }) {
  const { config } = useSettings()
  const save = useSave()
  const [w, setW] = useState<UpdateWindow>(config.source.autoUpdate ?? DEFAULT_WINDOW)
  return (
    <DialogForm onDone={onDone} onSubmit={() => save.mutateAsync((c) => withValue(c, 'source.autoUpdate', w))}>
      <UpdateWindowFields value={w} onChange={setW} />
    </DialogForm>
  )
}

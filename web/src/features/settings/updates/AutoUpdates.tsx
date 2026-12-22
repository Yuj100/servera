import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Group, Row } from '@/components/Pane'
import { UpdateWindowFields } from '@/components/UpdateWindowFields'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { FormError } from '@/components/ui/FormError'
import { Switch } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { noIdentity } from '@/lib/identity'
import { keys } from '@/lib/queries'
import type { UpgradeInfo, VersionInfo } from '@/lib/types'
import { DEFAULT_WINDOW, describeWindow } from '@/lib/updateWindow'
import { autoRow, series } from '@/lib/upgrade'
import { Identity } from '../Identity'

/**
 * Servera updating itself (ADR 0104), as a service's image does: a switch, and under it the window.
 * Turning it on, or moving the window, takes the password; turning it off does not.
 */
export function AutoUpdates({ v, u }: { v: VersionInfo; u: UpgradeInfo }) {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const off = useMutation({
    mutationFn: async () => {
      await api.setAutoUpgrade()
      await qc.refetchQueries({ queryKey: keys.upgrade })
    },
    meta: { silent: true }, // shown in the row
  })
  const { next, note, tone } = autoRow(v, u)
  return (
    <Group>
      <Row title="Update automatically" value={next} note={off.error ? errorMessage(off.error) : note} tone={off.error ? 'danger' : tone}>
        <Switch
          label="Update automatically"
          checked={!!u.auto && !off.isPending}
          onChange={(on) => {
            off.reset()
            if (on) setOpen(true)
            else off.mutate()
          }}
        />
      </Row>
      {u.auto && !off.isPending && <Row title="Update window" value={describeWindow(u.auto.window)} onPress={() => setOpen(true)} />}
      <DialogRoot open={open} onOpenChange={setOpen}>
        <WindowDialog v={v} u={u} onDone={() => setOpen(false)} />
      </DialogRoot>
    </Group>
  )
}

function WindowDialog({ v, u, onDone }: { v: VersionInfo; u: UpgradeInfo; onDone: () => void }) {
  const [major, minor] = series(v.current).split('.')
  return (
    <DialogContent
      title={u.auto ? 'Update Window' : 'Update Automatically'}
      description={`Servera installs ${major}.${minor}.x by itself, with a backup first. ${major}.${Number(minor) + 1} waits for you.`}
    >
      <WindowForm u={u} onDone={onDone} />
    </DialogContent>
  )
}

function WindowForm({ u, onDone }: { u: UpgradeInfo; onDone: () => void }) {
  const qc = useQueryClient()
  // What it was opened for stays, also while the answer comes in and the dialog goes.
  const [on] = useState(!!u.auto)
  const [w, setW] = useState(u.auto?.window ?? DEFAULT_WINDOW)
  const [id, setId] = useState(noIdentity)
  const save = useMutation({
    mutationFn: async () => {
      await api.setAutoUpgrade(w, id.password, id.code)
      await qc.refetchQueries({ queryKey: keys.upgrade })
    },
    meta: { silent: true }, // shown in the form
    onSuccess: onDone,
  })
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <UpdateWindowFields value={w} onChange={setW} />
      <Identity value={id} onChange={setId} />
      <FormError error={save.error} />
      <DialogFooter>
        <Button onClick={onDone}>Cancel</Button>
        <Button type="submit" variant="primary" loading={save.isPending} disabled={!id.password}>
          {on ? 'Save' : 'Turn On'}
        </Button>
      </DialogFooter>
    </form>
  )
}

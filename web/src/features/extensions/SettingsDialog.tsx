import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { PickList, Tick } from '@/components/ui/PickList'
import { api } from '@/lib/api'
import type { Extension } from '@/lib/extensions'
import { keys } from '@/lib/queries'
import { useProjectChoices } from './projects'
import { SettingFields } from './SettingFields'
import { changesOf, wrongSettings, type SettingDraft } from './settings'

/** Which projects an extension has, and what it was told at installing. */
export function SettingsDialog({ extension: x, open, onClose }: { extension: Extension; open: boolean; onClose: () => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Settings of ${x.name}`} description={<span className="wrap-anywhere">{`Version ${x.version}, from ${x.standing.from}`}</span>}>
        <Settings extension={x} onClose={onClose} />
      </DialogContent>
    </DialogRoot>
  )
}

function Settings({ extension: x, onClose }: { extension: Extension; onClose: () => void }) {
  const qc = useQueryClient()
  // As it was when this was opened: news of the extension does not change what somebody is choosing.
  const [had] = useState(x)
  const [chosen, setChosen] = useState(() => had.projects.map((p) => p.id))
  const [draft, setDraft] = useState<SettingDraft>({})
  const { all } = useProjectChoices(had.projects)
  const settings = changesOf(had.settings, draft)
  const moved = chosen.length !== had.projects.length || had.projects.some((p) => !chosen.includes(p.id))
  const save = useMutation({
    mutationFn: () => api.changeExtension(x.id, { ...(moved && { projects: chosen }), ...(Object.keys(settings).length > 0 && { settings }) }),
    meta: { silent: true }, // shown in the dialog
    onSuccess: (now) => {
      qc.setQueryData(keys.extension(x.id), now)
      void qc.invalidateQueries({ queryKey: keys.extensions })
      onClose()
    },
  })
  const wrong = wrongSettings(save.error)
  // One that asks for nothing in a project is given none.
  const asksForProjects = had.permissions.length > 0
  return (
    <Form className="flex flex-col gap-5" onSend={() => (moved || Object.keys(settings).length > 0 ? save.mutate() : onClose())}>
      {asksForProjects && (
        <PickList label="Projects" heading>
          {all.map((p) => (
            <Tick key={p.id} title={p.name} value={p.where} on={chosen.includes(p.id)} onChange={(on) => setChosen(on ? [...chosen, p.id] : chosen.filter((id) => id !== p.id))} />
          ))}
        </PickList>
      )}
      <SettingFields
        settings={had.settings}
        draft={draft}
        errors={wrong}
        onChange={(name, value) => {
          setDraft((d) => ({ ...d, [name]: value }))
          if (save.error) save.reset()
        }}
      />
      {save.error && !wrong && <FormError error={save.error} />}
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={save.isPending}>
          Save
        </Button>
      </DialogFooter>
    </Form>
  )
}

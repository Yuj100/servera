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
import { BuildServerFields } from './BuildServers'
import { useProjectChoices } from './projects'
import { SettingFields, SettingGroupFields } from './SettingFields'
import { asksForProjects, changesOf, draftOf, filledGroups, serversOf, versionLine, wrongSettings, type SettingDraft } from './settings'

/** Which projects an extension has, and what it was told at installing. */
export function SettingsDialog({ extension: x, open, onClose }: { extension: Extension; open: boolean; onClose: () => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Settings of ${x.name}`} description={<span className="wrap-anywhere">{versionLine(x)}</span>}>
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
  const [groups, setGroups] = useState(() => filledGroups(had.settings))
  const [servers, setServers] = useState(() => draftOf(had.buildServers))
  const limits = serversOf(servers)
  const limited = !!limits && (limits.most !== had.buildServers?.most || limits.hourly !== had.buildServers.hourly)
  const { all } = useProjectChoices(had.projects)
  const settings = changesOf(had.settings, draft, groups)
  const moved = chosen.length !== had.projects.length || had.projects.some((p) => !chosen.includes(p.id))
  const save = useMutation({
    mutationFn: () => api.changeExtension(x.id, { ...(moved && { projects: chosen }), ...(Object.keys(settings).length > 0 && { settings }), ...(limited && { buildServers: limits }) }),
    meta: { silent: true }, // shown in the dialog
    onSuccess: (now) => {
      qc.setQueryData(keys.extension(x.id), now)
      void qc.invalidateQueries({ queryKey: keys.extensions })
      onClose()
    },
  })
  const wrong = wrongSettings(save.error)
  const fill = (name: string, value: string) => {
    setDraft((d) => ({ ...d, [name]: value }))
    if (save.error) save.reset()
  }
  return (
    <Form className="flex flex-col gap-5" onSend={() => (moved || limited || Object.keys(settings).length > 0 ? save.mutate() : onClose())}>
      {asksForProjects(had) && (
        <PickList label="Projects" heading>
          {all.map((p) => (
            <Tick key={p.id} title={p.name} value={p.where} on={chosen.includes(p.id)} onChange={(on) => setChosen(on ? [...chosen, p.id] : chosen.filter((id) => id !== p.id))} />
          ))}
        </PickList>
      )}
      {servers && (
        <fieldset>
          <legend className="mb-2 text-body font-medium">Build Servers</legend>
          <BuildServerFields draft={servers} onChange={setServers} />
        </fieldset>
      )}
      <SettingFields
        settings={had.settings.filter((s) => !s.group)}
        draft={draft}
        errors={wrong}
        onChange={fill}
      />
      <SettingGroupFields settings={had.settings} draft={draft} errors={wrong} onChange={fill} groups={groups} onGroups={setGroups} />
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

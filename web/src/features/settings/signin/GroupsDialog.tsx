import { useMutation } from '@tanstack/react-query'
import { Plus, X } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { FormError } from '@/components/ui/FormError'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select } from '@/components/ui/Input'
import { PickList, Tick } from '@/components/ui/PickList'
import { api } from '@/lib/api'
import type { GroupMapping, SignInProvider } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { useKept } from '../useKept'
import { savedAs } from './providers'
import { RoleSelect } from './ProviderDialog'

/** A provider's groups that give workspaces (ADR 0073). A membership made by hand is never changed by them. */
export function GroupsDialog({ provider, onSaved, onClose }: { provider?: SignInProvider; onSaved: () => void; onClose: () => void }) {
  const p = useKept(provider)
  return (
    <DialogRoot open={provider !== undefined} onOpenChange={(o) => !o && onClose()}>
      {p && (
        <DialogContent size="lg" title={`Groups of ${p.name}`} description="Whoever joins a group gets its workspace, and loses it on leaving.">
          <GroupsForm
            provider={p}
            onCancel={onClose}
            onSaved={() => {
              onClose()
              onSaved()
            }}
          />
        </DialogContent>
      )}
    </DialogRoot>
  )
}

type Line = GroupMapping & { key: number }

function GroupsForm({ provider, onSaved, onCancel }: { provider: SignInProvider; onSaved: () => void; onCancel: () => void }) {
  const { workspaces } = useWorkspace()
  const blank = (key: number): Line => ({ key, group: '', workspaceId: workspaces[0]?.id ?? '', role: 'member' })
  // Opened without any, it starts with one to fill in.
  const [lines, setLines] = useState<Line[]>(() => (provider.groupMappings.length ? provider.groupMappings.map((m, key) => ({ ...m, key })) : [blank(0)]))
  const [only, setOnly] = useState(provider.requireGroup)
  const [claim, setClaim] = useState(provider.groupsClaim)
  const named = lines.filter((l) => l.group.trim())
  const save = useMutation({
    mutationFn: () =>
      api.updateSignInProvider(
        provider.id,
        savedAs(provider, {
          groupMappings: named.map(({ group, workspaceId, role }) => ({ group: group.trim(), workspaceId, role })),
          requireGroup: named.length > 0 && only,
          groupsClaim: claim.trim() || undefined,
        }),
      ),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onSaved,
  })
  const set = (key: number, patch: Partial<GroupMapping>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)))
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div className="flex flex-col gap-2 max-sm:gap-5">
        {lines.map((l) => (
          <div key={l.key} className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_40px] items-center gap-2 sm:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_116px_40px]">
            <Input aria-label="Group" autoComplete="off" spellCheck={false} placeholder="engineering" className="max-sm:col-span-2" value={l.group} onChange={(e) => set(l.key, { group: e.target.value })} />
            <span className="max-sm:order-1">
              <Select aria-label="Workspace" value={l.workspaceId} onChange={(e) => set(l.key, { workspaceId: e.target.value })}>
                {workspaces.map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.name}
                  </option>
                ))}
              </Select>
            </span>
            <span className="max-sm:order-1">
              <RoleSelect label="Role" value={l.role} onChange={(role) => set(l.key, { role })} />
            </span>
            <IconButton label={`Remove ${l.group || 'this group'}`} tooltip={false} onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}>
              <X className="size-4" />
            </IconButton>
          </div>
        ))}
        <Button variant="ghost" icon={<Plus className="mr-2 ml-px size-4" />} className="-ml-4 self-start" onClick={() => setLines((ls) => [...ls, blank(Math.max(-1, ...ls.map((l) => l.key)) + 1)])}>
          Add Group
        </Button>
      </div>
      {named.length > 0 && (
        <>
          <PickList label="Who can sign in">
            <Tick on={only} onChange={setOnly} title="Only people in these groups can sign in" />
          </PickList>
          <Field label={provider.kind === 'saml' ? 'Groups attribute' : 'Groups claim'} htmlFor="sso-claim">
            <Input id="sso-claim" autoComplete="off" spellCheck={false} placeholder="groups" value={claim} onChange={(e) => setClaim(e.target.value)} />
          </Field>
        </>
      )}
      <FormError error={save.error} />
      <DialogFooter>
        <Button onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={save.isPending}>
          Save
        </Button>
      </DialogFooter>
    </form>
  )
}

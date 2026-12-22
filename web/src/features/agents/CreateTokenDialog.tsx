import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { ProjectAccess } from '@/features/settings/ProjectAccess'
import { useProgress } from '@/features/settings/useKept'
import { shortDate } from '@/lib/format'
import { useCreateToken, useProjects } from '@/lib/queries'
import { ACCESS } from './keys'

interface Made {
  id: string
  token: string
  expiresAt: string | null
}

/** Making a token: its name, what it may touch and until when; then the token itself, once. */
export function CreateTokenDialog({ open, onOpenChange, onMade }: { open: boolean; onOpenChange: (open: boolean) => void; onMade: (id: string) => void }) {
  const [made, setMade] = useProgress<Made>(open)
  const close = () => {
    onOpenChange(false)
    if (made) onMade(made.id)
  }
  return (
    // What is shown once is not closed by a click beside it.
    <DialogRoot open={open} onOpenChange={(o) => (o ? onOpenChange(true) : !made && close())}>
      <DialogContent title={made ? 'Copy Your Token' : 'Create Token'} description={made && 'It is not shown again.'} hideClose={!!made}>
        {made ? (
          <>
            <CopyField value={made.token} label="Copy token" />
            {made.expiresAt && <p className="mt-2 text-caption text-fg-muted">Works until {shortDate(made.expiresAt)}</p>}
            <DialogFooter>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </>
        ) : (
          <TokenForm onMade={setMade} onCancel={close} />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function TokenForm({ onMade, onCancel }: { onMade: (made: Made) => void; onCancel: () => void }) {
  const projects = useProjects().data ?? []
  const [name, setName] = useState('')
  const [role, setRole] = useState<(typeof ACCESS)[number]['role']>('')
  const [days, setDays] = useState('90')
  /** null: every project. */
  const [only, setOnly] = useState<string[] | null>(null)
  // The form shows a failure itself.
  const create = useCreateToken({ silent: true })
  const ready = name.trim() !== '' && only?.length !== 0
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) create.mutate({ name: name.trim(), role, projects: only ?? [], expiresInDays: Number(days) }, { onSuccess: onMade })
      }}
    >
      <Field label="Name" htmlFor="token-name">
        <Input id="token-name" maxLength={100} autoComplete="off" placeholder="GitHub Actions" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <div className="grid grid-cols-2 gap-x-3 gap-y-2">
        <Field label="Access" htmlFor="token-access">
          <Select id="token-access" aria-describedby="token-access-hint" value={role} onChange={(e) => setRole(ACCESS.find((a) => a.role === e.target.value)?.role ?? '')}>
            {ACCESS.map((a) => (
              <option key={a.role} value={a.role}>
                {a.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Expires" htmlFor="token-expires">
          <Select id="token-expires" value={days} onChange={(e) => setDays(e.target.value)}>
            <option value="30">In 30 days</option>
            <option value="90">In 90 days</option>
            <option value="365">In a year</option>
            <option value="0">Never</option>
          </Select>
        </Field>
        <p id="token-access-hint" className="col-span-2 text-caption text-fg-subtle">
          {ACCESS.find((a) => a.role === role)?.hint}
        </p>
      </div>
      <ProjectAccess projects={projects} value={only} onChange={setOnly} />
      <FormError error={create.error} />
      <DialogFooter>
        <Button onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!ready}>
          Create
        </Button>
      </DialogFooter>
    </form>
  )
}

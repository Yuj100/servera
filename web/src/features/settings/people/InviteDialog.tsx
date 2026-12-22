import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { api } from '@/lib/api'
import type { Role, Workspace } from '@/lib/types'
import { useKept } from '../useKept'
import { rolesFor } from './people'

export type Sent = Awaited<ReturnType<typeof api.createInvite>>

/** Inviting someone: their email and role; then, when Servera sent no email itself, the link to pass on. */
export function InviteDialog({
  show,
  workspace,
  onSent,
  onClose,
}: {
  /** The form, or the link of an invitation that was made. */
  show: 'form' | Sent | undefined
  workspace: Workspace
  onSent: (sent: Sent) => void
  onClose: () => void
}) {
  const shown = useKept(show)
  const sent = typeof shown === 'object' ? shown : undefined
  return (
    <DialogRoot open={show !== undefined} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        hideClose={!!sent}
        title={sent ? 'Invitation Link' : `Invite to ${workspace.name}`}
        description={
          sent && (
            <>
              {sent.emailed && 'Emailed again. '}It works for 7 days, and only for <span className="break-words">{sent.invite.email}</span>.
            </>
          )
        }
      >
        {sent ? (
          <>
            <CopyField value={`${window.location.origin}/invite/${sent.token}`} label="Copy invitation link" />
            {sent.emailError && <p className="mt-2 text-caption break-words text-warning">The email could not be sent: {sent.emailError}</p>}
            <DialogFooter>
              <Button variant="primary" onClick={onClose}>
                Done
              </Button>
            </DialogFooter>
          </>
        ) : (
          <InviteForm workspace={workspace} onSent={onSent} onCancel={onClose} />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function InviteForm({ workspace, onSent, onCancel }: { workspace: Workspace; onSent: (sent: Sent) => void; onCancel: () => void }) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('member')
  const roles = rolesFor(workspace.role)
  const invite = useMutation({
    mutationFn: () => api.createInvite(workspace.id, email.trim(), role),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onSent,
  })
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (email.trim()) invite.mutate()
      }}
    >
      <div className="grid gap-x-3 gap-y-2 sm:grid-cols-[minmax(0,1fr)_132px]">
        <Field label="Email" htmlFor="invite-email">
          <Input id="invite-email" type="email" required autoComplete="off" placeholder="name@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <Field label="Role" htmlFor="invite-role" className="max-sm:mt-3">
          <Select id="invite-role" aria-describedby="invite-role-hint" value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {roles.map((r) => (
              <option key={r.role} value={r.role}>
                {r.label}
              </option>
            ))}
          </Select>
        </Field>
        <p id="invite-role-hint" className="text-caption text-fg-subtle sm:col-span-2">
          {roles.find((r) => r.role === role)?.hint}
        </p>
      </div>
      <FormError error={invite.error} />
      <DialogFooter>
        <Button onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={invite.isPending} disabled={!email.trim()}>
          Invite
        </Button>
      </DialogFooter>
    </form>
  )
}

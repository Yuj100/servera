import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DoneButton } from '@/components/ui/DoneButton'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { useCopy } from '@/lib/clipboard'
import { keys } from '@/lib/queries'
import { sentence } from '@/lib/sentence'
import type { Role, Workspace } from '@/lib/types'
import { rolesFor } from './people'

export type Sent = Awaited<ReturnType<typeof api.createInvite>>

/** Inviting someone: their email and role; then, when Servera sent no email itself, the link to pass on. */
export function InviteDialog({
  open,
  link,
  workspace,
  onClose,
}: {
  open: boolean
  /** The new link of an invitation there was; without it, the dialog asks whom to invite. */
  link?: Sent
  workspace: Workspace
  /** With the invitation that was made, if one was. */
  onClose: (made?: Sent) => void
}) {
  const [sent, setSent] = useState(link)
  const [seen, setSeen] = useState(false)
  const close = () => {
    if (sent) setSeen(true)
    onClose(sent)
  }
  return (
    // Left while the invitation was made, it comes back with the link.
    <DialogRoot open={open || (!!sent && !seen)} onOpenChange={(o) => !o && close()}>
      <DialogContent
        hideClose={!!sent}
        title={sent ? 'Invitation Link' : `Invite to ${workspace.name}`}
        description={
          sent && (
            <>
              {sent.emailed && 'Emailed again. '}
              {/* The reason stands where the way out of it does. */}
              {sent.emailError && <span className="text-warning">{sentence(sent.emailError)}. Send the link yourself. </span>}
              It works for 7 days, and only for <span className="break-words">{sent.invite.email}</span>.
            </>
          )
        }
      >
        <DialogStep step={sent ? 'link' : 'form'}>
          {sent ? (
            <Link url={`${window.location.origin}/invite/${sent.token}`} onDone={close} />
          ) : (
            <InviteForm workspace={workspace} onCancel={close} onSent={(s) => (s.emailed ? onClose(s) : setSent(s))} />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

/** The link, and to copy it as the thing to do here: nobody else will pass it on. */
function Link({ url, onDone }: { url: string; onDone: () => void }) {
  const { copied, copy } = useCopy(url)
  return (
    <>
      <Input readOnly aria-label="Invitation link" value={url} onFocus={(e) => e.currentTarget.select()} className="font-mono text-ellipsis" />
      <DialogFooter>
        <Button onClick={onDone}>Done</Button>
        <DoneButton variant="primary" done={copied} doneLabel="Copied" onClick={copy}>
          Copy Link
        </DoneButton>
      </DialogFooter>
    </>
  )
}

function InviteForm({ workspace, onSent, onCancel }: { workspace: Workspace; onSent: (sent: Sent) => void; onCancel: () => void }) {
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('member')
  const roles = rolesFor(workspace.role)
  const invite = useMutation({
    mutationFn: () => api.createInvite(workspace.id, email.trim(), role),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onSent,
    onSettled: () => qc.invalidateQueries({ queryKey: keys.workspaceMembers(workspace.id) }),
  })
  const why = invite.error ? errorMessage(invite.error) : ''
  // What is wrong with the address stands under it.
  const about = /valid email|already a member/.test(why)
  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (email.trim()) invite.mutate()
      }}
    >
      <div className="grid gap-x-3 gap-y-2 sm:grid-cols-[minmax(0,1fr)_132px]">
        <Field label="Email" htmlFor="invite-email" error={about && why}>
          <Input
            id="invite-email"
            type="email"
            autoComplete="off"
            placeholder="name@example.com"
            aria-invalid={about || undefined}
            value={email}
            onChange={(e) => {
              setEmail(e.target.value)
              if (invite.isError) invite.reset()
            }}
          />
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
        {/* What is wrong takes its line, so nothing moves. */}
        {!about && (
          <p id="invite-role-hint" className="text-caption text-fg-subtle sm:col-span-2">
            {roles.find((r) => r.role === role)?.hint}
          </p>
        )}
      </div>
      <FormError error={!about && invite.error} />
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" loading={invite.isPending} disabled={!email.trim()}>
          Invite
        </Button>
      </DialogFooter>
    </form>
  )
}

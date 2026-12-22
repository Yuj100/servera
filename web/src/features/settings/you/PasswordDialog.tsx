import { useMutation, useQuery } from '@tanstack/react-query'
import { Eye, EyeOff } from 'lucide-react'
import { useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { meQuery } from '@/lib/queries'
import { usePasskeys } from './usePasskeys'

const SHORTEST = 12

/** The field that a refusal is about, in the server's words. */
const fieldOf = (why: string) => (/new password/.test(why) ? 'next' : /current password/.test(why) ? 'current' : 'all')

/** A new password for the one that is known now; every other browser is signed out. */
export function PasswordDialog({ open, onOpenChange, onChanged }: { open: boolean; onOpenChange: (open: boolean) => void; onChanged: () => void }) {
  const passkeys = usePasskeys().list.length > 0
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Change Password" description={`Your other browsers are signed out.${passkeys ? ' Passkeys keep working: remove any that is not yours.' : ''}`}>
        <PasswordForm
          onClose={() => onOpenChange(false)}
          onChanged={() => {
            onOpenChange(false)
            onChanged()
          }}
        />
      </DialogContent>
    </DialogRoot>
  )
}

function PasswordForm({ onClose, onChanged }: { onClose: () => void; onChanged: () => void }) {
  const me = useQuery(meQuery)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [shown, setShown] = useState(false)
  const now = useRef<HTMLInputElement>(null)
  const change = useMutation({
    mutationFn: () => api.changePassword({ current, new: next }),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onChanged,
    // To be typed again, over what stands there.
    onError: (e) => {
      if (fieldOf(errorMessage(e)) !== 'current') return
      now.current?.focus()
      now.current?.select()
    },
  })
  const why = change.error ? errorMessage(change.error) : ''
  const about = change.error && fieldOf(why)
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => change.mutate()}
    >
      {/* For password managers: the account this password belongs to. */}
      <input type="text" name="username" autoComplete="username" value={me.data?.user.email ?? ''} readOnly hidden />
      <Field label="Current password" htmlFor="password-now" error={about === 'current' && why} wants={!current && 'Enter the password you have'}>
        <Input
          ref={now}
          id="password-now"
          type="password"
          autoComplete="current-password"
          aria-invalid={about === 'current' || undefined}
          value={current}
          onChange={(e) => {
            setCurrent(e.target.value)
            if (about === 'current') change.reset()
          }}
        />
      </Field>
      <Field label="New password" htmlFor="password-next" hint={`At least ${SHORTEST} characters`} error={about === 'next' && why} wants={next.length < SHORTEST && `Use at least ${SHORTEST} characters`}>
        <span className="relative">
          <Input
            id="password-next"
            type={shown ? 'text' : 'password'}
            autoComplete="new-password"
            spellCheck={false}
            className="pr-12"
            aria-invalid={about === 'next' || undefined}
            value={next}
            onChange={(e) => {
              setNext(e.target.value)
              if (about === 'next') change.reset()
            }}
          />
          <button
            type="button"
            aria-label={shown ? 'Hide' : 'Show'}
            aria-pressed={shown}
            onClick={() => setShown((s) => !s)}
            className="absolute top-1 right-1.5 inline-flex size-8 items-center justify-center rounded-full text-fg-muted hover:bg-surface-3 hover:text-fg"
          >
            {shown ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
          </button>
        </span>
      </Field>
      <FormError error={about === 'all' && change.error} />
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={change.isPending}>
          Change
        </Button>
      </DialogFooter>
    </Form>
  )
}

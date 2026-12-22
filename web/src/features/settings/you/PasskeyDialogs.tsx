import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage, isApiError } from '@/lib/api'
import { noIdentity } from '@/lib/identity'
import { answerOf, browserTrouble, creationOptions, forgetPasskey, isCancelled } from '@/lib/passkeys'
import { keys } from '@/lib/queries'
import type { AccountPasskeys, Passkey } from '@/lib/types'
import { Identity } from '../Identity'
import { browserName } from './signedIn'

/** The server waits five minutes for what the browser makes. */
const WAITS = 4.5 * 60_000

/**
 * Adding one: the password, then the browser's own question. Whoever closes that question can go on
 * without the password again, whose code would have been used up.
 */
export function AddPasskeyDialog({ open, onClose, onAdded }: { open: boolean; onClose: () => void; onAdded: (k: Passkey) => void }) {
  const qc = useQueryClient()
  const [identity, setIdentity] = useState(noIdentity)
  const confirmed = useRef<{ options: Record<string, unknown>; at: number }>(undefined)
  const add = useMutation({
    mutationFn: async () => {
      if (!confirmed.current || Date.now() - confirmed.current.at > WAITS) confirmed.current = { at: Date.now(), options: (await api.passkeyAddOptions(identity)).publicKey as Record<string, unknown> }
      const made = await navigator.credentials.create({ publicKey: creationOptions(confirmed.current.options) }).catch((err: unknown) => {
        if (isCancelled(err)) return null
        throw err
      })
      if (!made) return null
      // It works once.
      confirmed.current = undefined
      const key = await api.addPasskey({ browser: browserName(navigator.userAgent), credential: answerOf(made as PublicKeyCredential) }).catch((err: unknown) => {
        // The device has it and Servera refused it. Without an answer, or after a fault, Servera may have it too.
        if (isApiError(err) && err.status >= 400 && err.status < 500 && !err.message.includes('already in use')) forgetPasskey(window.location.hostname, made.id)
        throw err
      })
      return key
    },
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (key) => {
      if (!key) return
      qc.setQueryData<AccountPasskeys>(keys.passkeys, (d) => d && { ...d, passkeys: [...d.passkeys, key] })
      onAdded(key)
      onClose()
    },
  })
  const browser = browserTrouble(add.error)
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Add a Passkey" description="It signs you in with your fingerprint, your face or a PIN. Your password keeps working.">
        <Form className="flex flex-col gap-5" onSend={() => !add.isPending && add.mutate()}>
          <Identity
            value={identity}
            onChange={(v) => {
              setIdentity(v)
              confirmed.current = undefined
              if (add.isError) add.reset()
            }}
          />
          {browser ? <ErrorState message={browser} /> : <FormError error={add.error} />}
          <DialogFooter>
            <DialogCancel onClick={onClose} />
            <Button type="submit" variant="primary" loading={add.isPending}>
              Continue
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </DialogRoot>
  )
}

export function RenamePasskeyDialog({ passkey, open, onClose, onRenamed }: { passkey: Passkey; open: boolean; onClose: () => void; onRenamed: (id: string) => void }) {
  const qc = useQueryClient()
  const [name, setName] = useState(passkey.name)
  const rename = useMutation({
    mutationFn: (to: string) => api.renamePasskey(passkey.id, to),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (now) => {
      qc.setQueryData<AccountPasskeys>(keys.passkeys, (d) => d && { ...d, passkeys: d.passkeys.map((k) => (k.id === now.id ? now : k)) })
      onRenamed(now.id)
      onClose()
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Rename ${passkey.name}`}>
        <Form onSend={() => (name.trim() === passkey.name ? onClose() : rename.mutate(name.trim()))}>
          <Field label="Name" htmlFor="passkey-name" wants={!name.trim() && 'Enter a name'} error={rename.error && errorMessage(rename.error)}>
            <Input
              id="passkey-name"
              maxLength={60}
              autoComplete="off"
              aria-invalid={rename.isError || undefined}
              value={name}
              onFocus={(e) => e.target.select()}
              onChange={(e) => {
                setName(e.target.value)
                rename.reset()
              }}
            />
          </Field>
          <DialogFooter>
            <DialogCancel onClick={onClose} />
            <Button type="submit" variant="primary" loading={rename.isPending}>
              Rename
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </DialogRoot>
  )
}

export function RemovePasskeyDialog({ passkey, open, onClose, onRemoved }: { passkey: Passkey; open: boolean; onClose: () => void; onRemoved: () => void }) {
  const qc = useQueryClient()
  const [identity, setIdentity] = useState(noIdentity)
  const remove = useMutation({
    mutationFn: () => api.removePasskey(passkey.id, identity),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      forgetPasskey(passkey.host, passkey.credentialId)
      qc.setQueryData<AccountPasskeys>(keys.passkeys, (d) => d && { ...d, passkeys: d.passkeys.filter((k) => k.id !== passkey.id) })
      onRemoved()
      onClose()
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Remove ${passkey.name}?`} description="It cannot sign you in any more. Other browsers that signed in with it are signed out.">
        <Form className="flex flex-col gap-5" onSend={() => remove.mutate()}>
          <Identity
            value={identity}
            onChange={(v) => {
              setIdentity(v)
              if (remove.isError) remove.reset()
            }}
          />
          <FormError error={remove.error} />
          <DialogFooter>
            <DialogCancel onClick={onClose} />
            <Button type="submit" variant="danger" loading={remove.isPending}>
              Remove
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </DialogRoot>
  )
}

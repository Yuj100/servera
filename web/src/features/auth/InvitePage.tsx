import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Invitation } from '@/lib/types'
import { setCurrentWorkspace } from '@/lib/workspace'
import { AuthLayout } from './AuthLayout'
import { forgetSignInProvider, useSignInOptions } from '@/lib/signIn'
import { OrDivider, SignInButtons } from './SignInButtons'

const MIN_PASSWORD = 12

const roleText = (role: Invitation['role']) => (role === 'owner' || role === 'admin' ? `an ${role}` : `a ${role}`)

/**
 * Joining a workspace from an invitation link (ADR 0043): create the invited address's account,
 * sign in to it, or join with the account already signed in.
 */
export function InvitePage({ token }: { token: string }) {
  const invitation = useQuery({ queryKey: keys.invitation(token), queryFn: () => api.invitation(token), retry: false })
  const me = useQuery({ queryKey: keys.invitationAccount(token), queryFn: api.me, retry: false })
  const qc = useQueryClient()
  const sso = useSignInOptions()
  const navigate = useNavigate()

  const joined = async (workspaceId: string) => {
    qc.clear()
    await qc.fetchQuery({ queryKey: keys.me, queryFn: api.me })
    setCurrentWorkspace(workspaceId)
    await navigate({ to: '/' })
  }
  const accept = useMutation({
    mutationFn: (input?: { name: string; password: string }) => api.acceptInvitation(token, input),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (res) => joined(res.workspaceId),
  })

  if (invitation.isPending || me.isPending) {
    return <AuthLayout title="Invitation" subtitle="Opening it…">{null}</AuthLayout>
  }
  const inv = invitation.data
  if (!inv) {
    return (
      <AuthLayout title="This link does not work" subtitle="The invitation may have been mistyped or deleted. Ask for a new one.">
        {null}
      </AuthLayout>
    )
  }
  if (inv.state !== 'pending') {
    const why = { accepted: 'It has already been used.', revoked: 'It was revoked.', expired: 'It has expired.' }[inv.state]
    return (
      <AuthLayout title="This invitation is no longer valid" subtitle={`${why} Ask whoever invited you for a new one.`}>
        <Button className="h-10 w-full" onClick={() => void navigate({ to: '/login', search: { redirect: undefined } })}>
          Sign In
        </Button>
      </AuthLayout>
    )
  }

  const title = `Join ${inv.workspace}`
  const subtitle = `${inv.invitedBy || 'Someone'} invited ${inv.email} as ${roleText(inv.role)}.`
  const user = me.data?.user

  // Signed in: one button, if this is the invited address's account.
  if (user) {
    const same = user.email.toLowerCase() === inv.email.toLowerCase()
    return (
      <AuthLayout title={title} subtitle={subtitle}>
        <div className="flex flex-col gap-3">
          {same ? (
            <Button variant="primary" className="h-10 w-full text-lead" loading={accept.isPending} onClick={() => accept.mutate(undefined)}>
              Join {inv.workspace}
            </Button>
          ) : (
            <>
              <p className="rounded-card bg-surface-2 px-4 py-3 text-center text-body text-fg-muted">
                You are signed in as <span className="font-medium text-fg">{user.email}</span>. Sign out to join as {inv.email}.
              </p>
              <Button
               
                className="h-10 w-full"
                onClick={async () => {
                  forgetSignInProvider()
                  await api.logout()
                  qc.clear()
                  window.location.reload()
                }}
              >
                Sign Out
              </Button>
            </>
          )}
          {accept.error && <ErrorState message={errorMessage(accept.error)} />}
        </div>
      </AuthLayout>
    )
  }

  // An account exists: sign in, then come back here.
  if (inv.account) {
    return (
      <AuthLayout title={title} subtitle={subtitle}>
        <div className="flex flex-col gap-5">
        <SignInButtons redirect={`/invite/${token}`} />
        {(sso.data?.providers.length ?? 0) > 0 && <OrDivider />}
        <Button
          variant="primary"
          className="h-10 w-full text-lead"
          onClick={() => void navigate({ to: '/login', search: { redirect: `/invite/${token}` } })}
        >
          Sign In as {inv.email}
        </Button>
        </div>
      </AuthLayout>
    )
  }

  // A new account: through a provider (the invitation is accepted on the way, ADR 0065), or with a
  // password unless the installation signs in through its providers only.
  return (
    <AuthLayout title={title} subtitle={subtitle}>
      <div className="flex flex-col gap-5">
        <SignInButtons redirect="/" verb="Join" />
        {(sso.data?.providers.length ?? 0) > 0 && !sso.data?.providersOnly && <OrDivider />}
        {!sso.data?.providersOnly && (
          <NewAccount email={inv.email} pending={accept.isPending} error={accept.error} onSubmit={(input) => accept.mutate(input)} />
        )}
      </div>
    </AuthLayout>
  )
}

function NewAccount({
  email,
  pending,
  error,
  onSubmit,
}: {
  email: string
  pending: boolean
  error: unknown
  onSubmit: (input: { name: string; password: string }) => void
}) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [touched, setTouched] = useState(false)
  const tooShort = password.length > 0 && password.length < MIN_PASSWORD
  const mismatch = confirm.length > 0 && confirm !== password
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        setTouched(true)
        if (!name.trim() || password.length < MIN_PASSWORD || password !== confirm) return
        onSubmit({ name: name.trim(), password })
      }}
    >
      <Field label="Email" htmlFor="invite-email">
        <Input id="invite-email" type="email" autoComplete="username" value={email} readOnly className="text-fg-muted" />
      </Field>
      <Field label="Name" htmlFor="invite-name" error={touched && !name.trim() ? 'Enter your name.' : undefined}>
        <Input id="invite-name" autoComplete="name" autoFocus required value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field
        label="Password"
        htmlFor="invite-password"
        hint={`At least ${MIN_PASSWORD} characters.`}
        error={(touched || tooShort) && password.length < MIN_PASSWORD ? `Use at least ${MIN_PASSWORD} characters.` : undefined}
      >
        <Input
          id="invite-password"
          type="password"
          autoComplete="new-password"
          required
          aria-invalid={tooShort || undefined}
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      </Field>
      <Field label="Confirm password" htmlFor="invite-confirm" error={mismatch ? 'Passwords do not match.' : undefined}>
        <Input
          id="invite-confirm"
          type="password"
          autoComplete="new-password"
          required
          aria-invalid={mismatch || undefined}
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
        />
      </Field>
      {error ? <ErrorState message={errorMessage(error)} /> : null}
      <Button type="submit" variant="primary" className="mt-2 h-10 w-full text-lead" loading={pending}>
        Create Account and Join
      </Button>
    </form>
  )
}

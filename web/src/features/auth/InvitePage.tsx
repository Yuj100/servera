import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { api, isApiError } from '@/lib/api'
import { keys } from '@/lib/queries'
import { signOut as endSession, useSignInOptions } from '@/lib/signIn'
import type { Invitation } from '@/lib/types'
import { setCurrentWorkspace } from '@/lib/workspace'
import { AuthLayout, EmailAddress } from './AuthLayout'
import { DoorForm } from './DoorForm'
import { useEnter } from './enter'
import { once } from './once'
import { SignInButtons } from './SignInButtons'
import { checkName, checkNewPassword, troubleOf } from './words'

const ROLE: Record<Invitation['role'], string> = { owner: 'an owner', admin: 'an admin', member: 'a member', viewer: 'a viewer' }

/** Why an invitation no longer lets anyone in. */
const OVER = {
  accepted: { title: 'Invitation Already Used', line: 'Sign in with the account it made.' },
  revoked: { title: 'Invitation Withdrawn', line: 'Ask whoever sent it for a new one.' },
  expired: { title: 'Invitation Expired', line: 'Ask whoever sent it for a new one.' },
}

/**
 * Joining a workspace from an invitation link (ADR 0043): create the invited address's account,
 * sign in to it, or join with the account already signed in.
 */
export function InvitePage({ token }: { token: string }) {
  // A failure is an answer too: it stays on the page while it is asked again.
  const invitation = useQuery({
    queryKey: keys.invitation(token),
    queryFn: () => api.invitation(token).then(
      (invitation) => ({ invitation, error: undefined }),
      (error: unknown) => ({ invitation: undefined, error }),
    ),
  })
  const me = useQuery({ queryKey: keys.invitationAccount(token), queryFn: () => api.me().catch(() => null) })
  const options = useSignInOptions()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const enter = useEnter()

  const join = async (account?: { name: string; password: string }) => {
    const { workspaceId } = await api.acceptInvitation(token, account)
    setCurrentWorkspace(workspaceId)
    await enter('/')
  }
  /** Refused because something changed since the page was opened: it shows how that is now, or else the reason. */
  const look = async (err: unknown) => {
    if (isApiError(err) && [403, 409].includes(err.status)) {
      await Promise.all([keys.invitation(token), keys.invitationAccount(token), keys.signInOptions].map((queryKey) => qc.invalidateQueries({ queryKey })))
    }
    return troubleOf(err)
  }
  const [one] = useState(once)
  const joining = useMutation({
    mutationFn: () => join(),
    // The page shows a failure itself.
    meta: { silent: true },
    onError: look,
  })
  const signOut = useMutation({
    mutationFn: async () => {
      await endSession()
      qc.clear()
      await me.refetch()
    },
    // The page shows a failure itself.
    meta: { silent: true },
  })
  const toSignIn = ({ email, redirect }: { email?: string; redirect?: string } = {}) => void navigate({ to: '/login', search: { redirect }, state: { email } })

  if (!invitation.data || !me.isFetched || !options.isFetched) return <AuthLayout />
  const { invitation: inv, error } = invitation.data
  if (!inv) {
    return isApiError(error) && error.status === 404 ? (
      <AuthLayout title="This Link Does Not Work" line="A part of it may be missing, or the invitation was deleted. Ask for a new one.">
        <Button size="lg" className="w-full" onClick={() => toSignIn()}>
          Go to Sign In
        </Button>
      </AuthLayout>
    ) : (
      <AuthLayout title="Cannot Open This Invitation" line={troubleOf(error).text}>
        <Button variant="primary" size="lg" className="w-full" loading={invitation.isFetching} onClick={() => void invitation.refetch()}>
          Try Again
        </Button>
      </AuthLayout>
    )
  }
  if (inv.state !== 'pending') {
    const used = inv.state === 'accepted'
    return (
      <AuthLayout {...OVER[inv.state]}>
        <Button variant={used ? 'primary' : 'secondary'} size="lg" className="w-full" onClick={() => toSignIn(used ? { email: inv.email } : {})}>
          {used ? 'Sign In' : 'Go to Sign In'}
        </Button>
      </AuthLayout>
    )
  }

  const title = `Join ${inv.workspace}`
  const user = me.data?.user
  const mine = user?.email.toLowerCase() === inv.email.toLowerCase()
  const line = (
    <>
      {inv.invitedBy || 'Someone'} invited {mine ? 'you' : <EmailAddress>{inv.email}</EmailAddress>} as {ROLE[inv.role]}.
    </>
  )
  // Signed in as the one who is invited: one button.
  if (user && mine) {
    return (
      <AuthLayout title={title} line={line}>
        <Button variant="primary" size="lg" className="w-full" loading={joining.isPending} onClick={() => void one(() => joining.mutateAsync())}>
          Join
        </Button>
        <Refused because={joining.error} />
      </AuthLayout>
    )
  }
  // Signed in as someone else: they leave first.
  if (user) {
    return (
      <AuthLayout
        title={title}
        line={
          <>
            {line}
            <span className="mt-1 block">
              You are signed in as <EmailAddress>{user.email}</EmailAddress>.
            </span>
          </>
        }
      >
        <Button variant="primary" size="lg" className="w-full" loading={signOut.isPending} onClick={() => signOut.mutate()}>
          Sign Out and Continue
        </Button>
        <Refused because={signOut.error} />
      </AuthLayout>
    )
  }
  // Someone with an account signs in to it, and comes back here.
  if (inv.account) {
    return (
      <AuthLayout title={title} line={line}>
        <div className="flex flex-col gap-2.5">
          {!options.data?.providersOnly && (
            <Button variant="primary" size="lg" className="w-full" onClick={() => toSignIn({ email: inv.email, redirect: `/invite/${token}` })}>
              Sign In
            </Button>
          )}
          <SignInButtons redirect={`/invite/${token}`} />
        </div>
      </AuthLayout>
    )
  }
  // A new account: with a password, or through a provider, which accepts the invitation on the way (ADR 0065).
  return (
    <AuthLayout title={title} line={line}>
      <div className="flex flex-col gap-5">
        {!options.data?.providersOnly && (
          <DoorForm
            fields={[
              { name: 'name', label: 'Name', autoComplete: 'name', autoFocus: true, check: checkName },
              { name: 'password', label: 'Password', type: 'password', autoComplete: 'new-password', placeholder: 'At least 12 characters', check: checkNewPassword },
            ]}
            button="Join"
            send={(v) => join({ name: v.name.trim(), password: v.password })}
            explain={look}
          >
            {/* What a password manager keeps the password under. */}
            <input type="email" name="email" autoComplete="username" value={inv.email} readOnly tabIndex={-1} aria-hidden className="sr-only" />
          </DoorForm>
        )}
        <SignInButtons redirect="/" verb="Join" />
      </div>
    </AuthLayout>
  )
}

/** Why the one button of a page did nothing. */
function Refused({ because }: { because: unknown }) {
  if (!because) return null
  return (
    <p role="alert" className="mt-3 text-center text-caption text-balance text-danger">
      {troubleOf(because).text}
    </p>
  )
}

import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { useSignInOptions } from '@/lib/signIn'
import { AuthLayout, QuietButton } from './AuthLayout'
import { DoorForm } from './DoorForm'
import { useEnter } from './enter'
import { SecondStep } from './SecondStep'
import { SignInButtons } from './SignInButtons'
import { checkEmail, checkPassword } from './words'

/** Signing in to a protected domain (ADR 0058) goes on through the server, not the dashboard. */
const isEdge = (path?: string) => !!path?.startsWith('/api/edge/')

/** Sign in: the password or an identity provider, then, for an account that asks for it, a code (ADR 0034). */
export function LoginPage() {
  const { redirect, sso_error: refused } = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const enter = useEnter()
  const options = useSignInOptions()
  // Someone who is signed in goes on: they came by an old bookmark, or signed in in another tab.
  const already = useQuery({ queryKey: keys.signedIn, queryFn: () => api.me().catch(() => null), gcTime: 0 })
  const goesOn = !!already.data && !isEdge(redirect)
  useEffect(() => {
    if (goesOn) void navigate({ href: redirect ?? '/', replace: true })
  }, [goesOn, navigate, redirect])
  const [email, setEmail] = useState('')
  const [challenge, setChallenge] = useState<string>()
  /** Why the second step sent them back to the first. */
  const [back, setBack] = useState<string>()
  // With providers only, the password is the administrators' way in, folded away.
  const [password, setPassword] = useState(false)

  const signedIn = () =>
    isEdge(redirect)
      ? // The page is on its way out: whoever waits for this keeps waiting until it is gone.
        new Promise<void>(() => window.location.assign(redirect!))
      : enter(redirect ?? '/')

  // Fetched, not pending: what is typed here outlives a second look when the window gets the focus back.
  if (!options.isFetched || !already.isFetched || goesOn) return <AuthLayout />
  if (challenge) {
    return (
      <SecondStep
        challenge={challenge}
        onSignedIn={signedIn}
        onBack={(why) => {
          setBack(why)
          setChallenge(undefined)
        }}
      />
    )
  }
  const { providers = [], providersOnly = false } = options.data ?? {}
  return (
    <AuthLayout
      title="Sign In to Servera"
      line={
        refused && (
          <span role="alert" className="text-danger">
            {refused}
          </span>
        )
      }
    >
      <div className="flex flex-col gap-5">
        {(!providersOnly || password) && (
          <DoorForm
            fields={[
              { name: 'email', label: 'Email', type: 'email', autoComplete: 'username', autoFocus: !email, defaultValue: email, check: checkEmail },
              { name: 'password', label: 'Password', type: 'password', autoComplete: 'current-password', autoFocus: !!email, check: checkPassword },
            ]}
            button="Sign In"
            trouble={back ? { field: 'password', text: back } : undefined}
            send={async (v) => {
              setEmail(v.email.trim())
              const r = await api.login({ email: v.email.trim(), password: v.password })
              if ('challenge' in r) setChallenge(r.challenge)
              else await signedIn()
            }}
          />
        )}
        {providers.length > 0 && <SignInButtons redirect={redirect ?? '/'} auto={!refused} />}
        {providersOnly && !password && (
          <div className="flex justify-center">
            <QuietButton onClick={() => setPassword(true)}>Use a Password</QuietButton>
          </div>
        )}
      </div>
    </AuthLayout>
  )
}

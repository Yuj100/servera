import { useQuery } from '@tanstack/react-query'
import { useLocation, useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { isEdge, useSignInOptions } from '@/lib/signIn'
import { AuthLayout, QuietButton } from './AuthLayout'
import { DoorForm } from './DoorForm'
import { useEnter } from './enter'
import { LockedOut } from './LockedOut'
import { SecondStep } from './SecondStep'
import { SignInButtons } from './SignInButtons'
import { checkEmail, checkPassword, troubleOf } from './words'

declare module '@tanstack/history' {
  interface HistoryState {
    /** Whose account a link to the sign-in page is about: an invitation's. */
    email?: string
  }
}

/** Sign in: the password or an identity provider, then, for an account that asks for it, a code (ADR 0034). */
export function LoginPage() {
  const { redirect, sso_error: refused } = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const enter = useEnter()
  const options = useSignInOptions()
  // Nobody was signed in when the page opened (router.tsx); whoever signs in in another tab goes on here too.
  const { data: user } = useQuery({ queryKey: keys.signedIn, queryFn: () => api.me().catch(() => null), initialData: null, gcTime: 0 })
  // Whoever signs in on this page has their own way in, which that must not cut short.
  const [entering, setEntering] = useState(false)
  const goesOn = !!user && !entering && !isEdge(redirect)
  useEffect(() => {
    if (goesOn) void navigate({ href: redirect ?? '/', replace: true })
  }, [goesOn, navigate, redirect])
  const invited = useLocation({ select: (l) => l.state.email })
  const [email, setEmail] = useState(invited ?? '')
  const [challenge, setChallenge] = useState<string>()
  /** Why the second step sent them back to the first. */
  const [back, setBack] = useState<string>()
  // With providers only, the password is the administrators' way in, folded away.
  const [password, setPassword] = useState(false)
  const [forgot, setForgot] = useState(false)

  const signedIn = async () => {
    setEntering(true)
    // The page is on its way out: whoever waits for this keeps waiting until it is gone.
    if (isEdge(redirect)) return new Promise<void>(() => window.location.assign(redirect!))
    return enter(redirect ?? '/').catch((err: unknown) => {
      setEntering(false)
      throw err
    })
  }

  if (!options.isFetched || goesOn) return <AuthLayout />
  if (forgot) return <LockedOut lost="password" email={email} onBack={() => setForgot(false)} />
  if (challenge) {
    return (
      <SecondStep
        challenge={challenge}
        email={email}
        onSignedIn={signedIn}
        onBack={(why) => {
          setBack(why)
          setChallenge(undefined)
        }}
      />
    )
  }
  const providersOnly = options.data?.providersOnly ?? false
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
            explain={(err) => {
              const t = troubleOf(err)
              return t.field === 'password' ? { ...t, way: { label: 'Forgot it?', go: () => setForgot(true) } } : t
            }}
            send={async (v) => {
              setEmail(v.email.trim())
              const r = await api.login({ email: v.email.trim(), password: v.password })
              if ('challenge' in r) setChallenge(r.challenge)
              else await signedIn()
            }}
          />
        )}
        {!(providersOnly && password) && <SignInButtons redirect={redirect ?? '/'} auto={!refused} />}
        {providersOnly && (
          <div className="flex justify-center">
            <QuietButton onClick={() => setPassword(!password)}>{password ? 'Back' : 'Use a Password'}</QuietButton>
          </div>
        )}
      </div>
    </AuthLayout>
  )
}

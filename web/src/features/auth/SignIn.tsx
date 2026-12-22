import { useQuery } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useState, type ReactNode } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { useSignInOptions } from '@/lib/signIn'
import type { Me } from '@/lib/types'
import { AuthLayout, QuietButton } from './AuthLayout'
import { DoorForm } from './DoorForm'
import { LockedOut } from './LockedOut'
import { SecondStep } from './SecondStep'
import { SignInButtons } from './SignInButtons'
import { usePasskey } from './usePasskey'
import { checkEmail, checkPassword, troubleOf } from './words'

/**
 * Sign in: the password, a passkey or an identity provider, then, for an account that asks for it, a code (ADR 0034).
 * It is a page of its own (LoginPage), and stands over one whose session ended (app/SignInAgain.tsx).
 */
export function SignIn({
  line,
  email: known = '',
  redirect,
  auto,
  beside,
  onSignedIn,
  onElsewhere,
}: {
  /** Why one is asked. */
  line?: ReactNode
  email?: string
  /** Where a trip through a provider leads back to. */
  redirect: string
  /** Goes to the provider of last time by itself. */
  auto: boolean
  /** A provider opens beside this page, which stays. */
  beside?: boolean
  /** They are signed in. The button works until this is done. */
  onSignedIn: () => Promise<void>
  /** Somebody signed in in another tab. */
  onElsewhere?: (me: Me) => void
}) {
  const options = useSignInOptions()
  // Nobody was signed in when this opened; whoever signs in in another tab goes on here too.
  const { data: me } = useQuery({ queryKey: keys.signedIn, queryFn: () => api.me().catch(() => null), initialData: null, gcTime: 0 })
  // Whoever signs in on this page has their own way in, which that must not cut short.
  const [entering, setEntering] = useState(false)
  const other = !entering && onElsewhere ? me : null
  const goOn = useEffectEvent((me: Me) => onElsewhere?.(me))
  useEffect(() => {
    if (other) goOn(other)
  }, [other])
  const [email, setEmail] = useState(known)
  const [challenge, setChallenge] = useState<string>()
  /** Why the second step sent them back to the first. */
  const [back, setBack] = useState<string>()
  // With providers only, the password is the administrators' way in, folded away.
  const [password, setPassword] = useState(false)
  const [forgot, setForgot] = useState(false)

  const signedIn = async () => {
    setEntering(true)
    return onSignedIn().catch((err: unknown) => {
      setEntering(false)
      throw err
    })
  }

  const providersOnly = options.data?.providersOnly ?? false
  const form = options.isFetched && !other && !forgot && !challenge && (!providersOnly || password)
  const passkey = usePasskey({ origin: options.data?.passkeyOrigin, shown: form, onSignedIn: signedIn })

  if (!options.isFetched || other) return <AuthLayout />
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
  return (
    <AuthLayout title="Sign In to Servera" line={line}>
      <div className="flex flex-col gap-5" onSubmit={passkey.quiet}>
        {form && (
          <DoorForm
            quiet={passkey.busy || !!passkey.trouble}
            fields={[
              { name: 'email', label: 'Email', type: 'email', autoComplete: passkey.works ? 'username webauthn' : 'username', autoFocus: !email, defaultValue: email, check: checkEmail },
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
        {!(providersOnly && password) && <SignInButtons redirect={redirect} auto={auto} beside={beside} />}
        {(providersOnly || passkey.works) && (
          <div className="flex flex-col items-center gap-3">
            <div className="flex justify-center gap-4">
              {passkey.works && (
                <QuietButton busy={passkey.busy} onClick={() => void passkey.press()}>
                  Use a Passkey
                </QuietButton>
              )}
              {providersOnly && <QuietButton onClick={() => setPassword(!password)}>{password ? 'Back' : 'Use a Password'}</QuietButton>}
            </div>
            {passkey.trouble && (
              <p role="alert" className="text-center text-caption text-balance text-danger">
                {passkey.trouble}
              </p>
            )}
          </div>
        )}
      </div>
    </AuthLayout>
  )
}

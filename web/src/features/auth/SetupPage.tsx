import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useCallback, useEffect, useRef, useState } from 'react'
import { usePageTitle } from '@/app/usePageTitle'
import { Button } from '@/components/ui/Button'
import { api, isApiError } from '@/lib/api'
import { still } from '@/lib/motion'
import { setupQuery } from '@/lib/queries'
import { AuthLayout } from './AuthLayout'
import { useDoor } from './door'
import { DoorForm } from './DoorForm'
import { useEnter } from './enter'
import { checkNewEmail, checkNewPassword, troubleOf } from './words'

/** The installer's link carries the token after its #, which browsers send to nobody and write in no log. */
const tokenOfLink = () => new URLSearchParams(window.location.hash.slice(1)).get('token') ?? ''

/** The first account of an installation: who owns it. */
export function SetupPage() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const enter = useEnter()
  const { data } = useQuery(setupQuery)
  const [token] = useState(tokenOfLink)
  // Asked for only when the link did not bring the right one.
  const [askToken, setAskToken] = useState(!token)
  /** What ended this page, since there is an account now: one signs in to it. */
  const [over, setOver] = useState<{ title: string; line: string; email?: string }>()
  const [welcome, setWelcome] = useState(firstTime)
  const welcomed = useCallback(() => setWelcome(false), [])

  if (welcome) return <Welcome onEnd={welcomed} />
  if (over) {
    return (
      <AuthLayout picture title={over.title} line={over.line}>
        <Button variant="primary" size="lg" className="w-full" onClick={() => void navigate({ to: '/login', search: { redirect: undefined }, state: { email: over.email } })}>
          Sign In
        </Button>
      </AuthLayout>
    )
  }
  const withToken = askToken && data?.setupTokenRequired !== false
  return (
    <AuthLayout picture title="Create Your Account">
      <DoorForm
        fields={[
          ...(withToken
            ? [
                {
                  name: 'token' as const,
                  label: 'Setup token',
                  autoComplete: 'off',
                  spellCheck: false,
                  autoFocus: true,
                  defaultValue: token,
                  hint: 'The installer printed it. It is also SERVERA_SETUP_TOKEN in /opt/servera/.env.',
                  check: (v: string) => (v.trim() ? undefined : 'Enter the token the installer printed.'),
                },
              ]
            : []),
          { name: 'name', label: 'Name', autoComplete: 'name', autoFocus: !withToken },
          { name: 'email', label: 'Email', type: 'email', autoComplete: 'username', check: checkNewEmail },
          { name: 'password', label: 'Password', type: 'password', autoComplete: 'new-password', placeholder: 'At least 12 characters', check: checkNewPassword },
        ]}
        button="Create Account"
        send={async (v) => {
          await api.setup({ name: v.name.trim(), email: v.email.trim(), password: v.password, setupToken: (v.token ?? token).trim() })
          qc.setQueryData(setupQuery.queryKey, { needsSetup: false, setupTokenRequired: false })
          await enter('/new').catch((err: unknown) => setOver({ title: 'Your Account Is Ready', line: troubleOf(err).text, email: v.email.trim() }))
        }}
        explain={(err) => {
          if (isApiError(err) && err.status === 409) {
            setOver({ title: 'Already Set Up', line: 'Someone created the first account before you. Ask them for an invitation.' })
            return undefined
          }
          const t = troubleOf(err)
          if (t.field === 'token') setAskToken(true)
          return t
        }}
      />
    </AuthLayout>
  )
}

const WELCOMED = 'servera.welcomed'
const firstTime = () => !still() && !sessionStorage.getItem(WELCOMED)

/** Once in an installation's life: its name, alone, while the light comes up the road. Any key goes on. */
function Welcome({ onEnd }: { onEnd: () => void }) {
  const words = useRef<HTMLHeadingElement>(null)
  useDoor(words)
  usePageTitle()
  useEffect(() => {
    sessionStorage.setItem(WELCOMED, '1')
    const shown = words.current?.animate(
      [
        { opacity: 0, transform: 'translateY(8px)', offset: 0, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
        { opacity: 0, transform: 'translateY(8px)', offset: 0.12, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
        { opacity: 1, transform: 'none', offset: 0.42 },
        { opacity: 1, transform: 'none', offset: 0.91, easing: 'cubic-bezier(0.4, 0, 1, 1)' },
        { opacity: 0, transform: 'none', offset: 1 },
      ],
      { duration: 2600, fill: 'both' },
    )
    if (!shown) return
    shown.onfinish = onEnd
    const skip = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return
      // The name has the focus at once, and the key would be its first letter.
      e.preventDefault()
      onEnd()
    }
    window.addEventListener('keydown', skip)
    return () => {
      shown.onfinish = null
      window.removeEventListener('keydown', skip)
    }
  }, [onEnd])
  return (
    <main className="flex min-h-full items-center justify-center px-6" onClick={onEnd}>
      <h1 ref={words} className="text-center text-display leading-[1.1] font-semibold tracking-[-0.03em] text-balance sm:text-hero">
        Welcome to Servera
      </h1>
    </main>
  )
}

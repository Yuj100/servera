import { useMutation } from '@tanstack/react-query'
import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { AuthLayout } from '@/features/auth/AuthLayout'
import { goThrough } from '@/features/auth/door'
import { OFFLINE, fullSentence } from '@/features/auth/words'
import { api, errorMessage, isApiError } from '@/lib/api'
import { isAway, isOffline } from '@/lib/away'

export function NotFound() {
  return (
    <AuthLayout title="Nothing Is Here">
      <ToProjects />
    </AuthLayout>
  )
}

function ToProjects() {
  const router = useRouter()
  return (
    <Button variant="primary" size="lg" className="w-full" onClick={() => void goThrough(() => router.navigate({ to: '/' }))}>
      Go to Projects
    </Button>
  )
}

/** A part of the dashboard could not be loaded: nobody answers, or an update replaced it. */
const isPartMissing = (err: unknown) => /dynamically imported module|module script failed/i.test(errorMessage(err))

/** The window was reloaded a moment ago: what is broken all the same, another reload does not mend. */
const justReloaded = () =>
  performance.now() < 20_000 && performance.getEntriesByType('navigation').some((n) => (n as PerformanceNavigationTiming).type === 'reload')

export function RouteError({ error }: ErrorComponentProps) {
  const router = useRouter()
  const [inVain] = useState(justReloaded)
  const [broken, setBroken] = useState(false)
  if (isAway(error)) return <Away onBack={() => goThrough(() => router.invalidate())} />
  if (isPartMissing(error) && !broken) return <Away unsure onBack={async () => (inVain ? setBroken(true) : window.location.reload())} />
  if (isApiError(error)) {
    return (
      <AuthLayout title="Cannot Open This Page" line={fullSentence(errorMessage(error))}>
        <Button variant="primary" size="lg" className="w-full" onClick={() => void goThrough(() => router.invalidate())}>
          Try Again
        </Button>
      </AuthLayout>
    )
  }
  return (
    <AuthLayout title="This Page Broke">
      {inVain && router.state.location.pathname !== '/' ? (
        <ToProjects />
      ) : (
        <Button variant="primary" size="lg" className="w-full" onClick={() => window.location.reload()}>
          Reload
        </Button>
      )}
      {/* For whoever is asked about it, as the browser said it. */}
      <p className="mt-5 text-center font-mono text-caption break-words text-fg-muted">{errorMessage(error)}</p>
    </AuthLayout>
  )
}

/** Seconds until the next try, after so many that nobody answered. */
const waitAfter = (tries: number) => [2, 3, 5, 8][tries] ?? 10

/**
 * Nobody answers: it is tried again by itself, sooner at first, and at once when the device is back online.
 * While that is only a guess (`unsure`), Servera is asked before anything is said.
 */
function Away({ unsure = false, onBack }: { unsure?: boolean; onBack: () => Promise<unknown> }) {
  const [tries, setTries] = useState(0)
  const [left, setLeft] = useState(unsure ? 0 : waitAfter(0))
  const [offline, setOffline] = useState(isOffline)
  const { mutate: knock, isPending: knocking } = useMutation({
    mutationFn: api.getSetup,
    // The page says it itself.
    meta: { silent: true },
    onSuccess: onBack,
    onError: () => {
      setTries(tries + 1)
      setLeft(waitAfter(tries + 1))
    },
  })
  useEffect(() => {
    if (knocking) return
    if (left <= 0) {
      knock()
      return
    }
    const t = setTimeout(() => setLeft(left - 1), 1000)
    return () => clearTimeout(t)
  }, [left, knocking, knock])
  useEffect(() => {
    const look = () => {
      setOffline(isOffline())
      if (!document.hidden) setLeft(0)
    }
    window.addEventListener('online', look)
    window.addEventListener('offline', look)
    document.addEventListener('visibilitychange', look)
    return () => {
      window.removeEventListener('online', look)
      window.removeEventListener('offline', look)
      document.removeEventListener('visibilitychange', look)
    }
  }, [])
  if (unsure && tries === 0) return <AuthLayout />
  return (
    <AuthLayout
      title="Cannot Reach Servera"
      line={<span className="tabular-nums">{offline ? OFFLINE : knocking ? 'Trying again…' : `Trying again in ${Math.max(1, left)} s`}</span>}
    >
      <Button variant="primary" size="lg" className="w-full" loading={knocking && !offline} onClick={() => knock()}>
        Try Again
      </Button>
    </AuthLayout>
  )
}

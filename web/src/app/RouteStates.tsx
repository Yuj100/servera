import { useMutation } from '@tanstack/react-query'
import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { AuthLayout } from '@/features/auth/AuthLayout'
import { OFFLINE, fullSentence } from '@/features/auth/words'
import { api, errorMessage, isApiError } from '@/lib/api'
import { isAway, isOffline } from '@/lib/away'
import { giveFocusBack } from '@/lib/focus'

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
    <Button variant="primary" size="lg" className="w-full" onClick={() => void router.navigate({ to: '/' })}>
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
  // It opens by itself, so without the loader that invalidating shows in between.
  if (isAway(error)) return <Away onBack={() => router.navigate({ href: router.state.location.href, replace: true })} />
  if (isPartMissing(error) && !broken) return <Away unsure onBack={async () => (inVain ? setBroken(true) : window.location.reload())} />
  if (isApiError(error)) {
    return (
      <AuthLayout title="Cannot Open This Page" line={fullSentence(errorMessage(error))}>
        <Button variant="primary" size="lg" className="w-full" onClick={() => void router.invalidate()}>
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
  const [offline, setOffline] = useState(isOffline)
  const { mutate: knock, isPending: knocking, variables: byHand } = useMutation({
    mutationFn: (_byHand: boolean) => api.getSetup(),
    // The page says it itself.
    meta: { silent: true },
    onSuccess: onBack,
    onError: async (_err, byHand) => {
      // The refusal may come at once: whoever pressed sees that it was asked.
      if (byHand) await new Promise((done) => setTimeout(done, 400))
      setTries((n) => n + 1)
    },
  })
  useEffect(() => {
    const look = () => {
      setOffline(isOffline())
      if (!document.hidden && !knocking) knock(false)
    }
    const next = knocking ? undefined : setTimeout(() => knock(false), unsure && tries === 0 ? 0 : waitAfter(tries) * 1000)
    window.addEventListener('online', look)
    window.addEventListener('offline', look)
    document.addEventListener('visibilitychange', look)
    return () => {
      clearTimeout(next)
      window.removeEventListener('online', look)
      window.removeEventListener('offline', look)
      document.removeEventListener('visibilitychange', look)
    }
  }, [unsure, tries, knocking, knock])
  const button = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    // It could not be pressed for a moment, which took the focus from it.
    if (byHand && !knocking && button.current) giveFocusBack(button.current)
  }, [byHand, knocking])
  if (unsure && tries === 0) return <AuthLayout />
  return (
    <AuthLayout title="Cannot Reach Servera" line={offline && OFFLINE}>
      <Button ref={button} variant="primary" size="lg" className="w-full" loading={knocking && byHand} onClick={() => knock(true)}>
        Try Again
      </Button>
    </AuthLayout>
  )
}

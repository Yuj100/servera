import { useEffect, useEffectEvent, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { api, isApiError } from '@/lib/api'
import { challengeFrom } from '@/lib/challenge'
import { answerOf, askPasskey, forgetPasskey, passkeysWorkHere } from '@/lib/passkeys'
import { AuthLayout } from './AuthLayout'
import { once } from './once'
import { passkeyTrouble } from './words'

const OVER = { title: 'This Request Is Over', line: 'Start again in the app.' }
const NONE = { title: 'No Passkey Here', line: 'Use your password in the app.' }

/**
 * Where a paired app sends a person who confirms a step with a passkey (ADR 0130): only a browser at the
 * dashboard's own address can ask for one. The page says which device asks, and goes back to the app with a
 * code that is good for that app alone.
 */
export function ConfirmPage({ request }: { request: string }) {
  const [device, setDevice] = useState<string>()
  const [end, setEnd] = useState(request ? (passkeysWorkHere(window.location.origin) ? undefined : NONE) : OVER)
  const [trouble, setTrouble] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [back, setBack] = useState<string>()
  const [one] = useState(once)
  const [challenge] = useState(() =>
    challengeFrom(async () => {
      const options = await api.confirmPageOptions({ request })
      setDevice(options.device)
      return options
    }),
  )

  const failed = (err: unknown) => {
    if (isApiError(err) && err.status === 404) setEnd(OVER)
    else if (isApiError(err) && err.status === 409) setEnd(NONE)
    else setTrouble(passkeyTrouble(err))
  }
  const ready = useEffectEvent(() => void challenge.get().then(() => setTrouble(undefined), failed))
  const renew = useEffectEvent(() => {
    if (challenge.old() && !busy && document.visibilityState === 'visible') ready()
  })
  const open = !end && !back
  useEffect(() => {
    if (!open) return
    ready()
    const t = setInterval(() => renew(), 30_000)
    return () => clearInterval(t)
  }, [open])

  const confirm = async () => {
    setBusy(true)
    setTrouble(undefined)
    try {
      const credential = await askPasskey(await challenge.get())
      if (!credential) return
      challenge.spent()
      try {
        const { redirect } = await api.confirmPage({ request, credential: answerOf(credential) })
        setBack(redirect)
        window.location.assign(redirect)
      } catch (err) {
        if (isApiError(err) && err.code === 'passkey_removed') forgetPasskey(window.location.hostname, credential.id)
        // The next press asks at once again.
        void challenge.get().catch(() => {})
        throw err
      }
    } catch (err) {
      failed(err)
    } finally {
      setBusy(false)
    }
  }

  if (back)
    return (
      <AuthLayout title="Confirmed" line="Go on in the app.">
        <DrawnCheck className="mx-auto size-10 text-success" />
        {/* The browser may not have let the page open the app by itself. */}
        <Button size="lg" className="mt-8 w-full" onClick={() => window.location.assign(back)}>
          Open Servera
        </Button>
      </AuthLayout>
    )
  if (end) return <AuthLayout {...end} />
  if (!device && !trouble) return <AuthLayout />
  return (
    <AuthLayout
      title="Confirm It Is You"
      line={
        device && (
          <>
            <span className="text-fg">{device}</span> asks.
          </>
        )
      }
    >
      <Button variant="primary" size="lg" className="w-full" loading={busy} onClick={() => void one(confirm)}>
        Use a Passkey
      </Button>
      {trouble && (
        <p role="alert" className="mt-4 text-center text-caption text-balance text-danger">
          {trouble}
        </p>
      )}
    </AuthLayout>
  )
}

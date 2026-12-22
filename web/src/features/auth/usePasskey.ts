import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { api, isApiError } from '@/lib/api'
import { answerOf, forgetPasskey, isCancelled, passkeysWorkHere, requestOptions, suggestsPasskeys } from '@/lib/passkeys'
import { passkeyTrouble } from './words'

/** The server takes an answer for five minutes; a challenge this old is changed for a new one. */
const FRESH = 4 * 60_000
/** What comes back sooner was no person: suggesting anew would go round and round. */
const AT_ONCE = 1000

/**
 * Signing in with a passkey (ADR 0111), both ways: the browser suggests one in the email field, and a
 * button asks for one. The challenge is there before it is needed, so the browser's question comes on the
 * press itself. There is one question at a time: the button takes the suggestion back, and it returns
 * when the person closed the question.
 */
export function usePasskey({ origin, shown, onSignedIn }: { origin?: string; /** The email field is on the page. */ shown: boolean; onSignedIn: () => Promise<void> }) {
  const works = shown && passkeysWorkHere(origin)
  const [busy, setBusy] = useState(false)
  const [trouble, setTrouble] = useState<string>()
  /** Counted up to suggest anew. */
  const [round, setRound] = useState(0)
  const waiting = useRef<{ options: Record<string, unknown>; at: number }>(undefined)
  const asking = useRef<AbortController>(undefined)

  /** The browser's question; undefined when the page took it back. */
  const question = async (suggest: boolean) => {
    asking.current?.abort()
    const mine = new AbortController()
    asking.current = mine
    if (!waiting.current || Date.now() - waiting.current.at > FRESH) waiting.current = { at: Date.now(), options: (await api.passkeyOptions()).publicKey as Record<string, unknown> }
    if (mine.signal.aborted) return undefined
    const credential = await navigator.credentials.get({ publicKey: requestOptions(waiting.current.options), signal: mine.signal, ...(suggest && { mediation: 'conditional' as const }) })
    return mine.signal.aborted ? undefined : ((credential as PublicKeyCredential | null) ?? undefined)
  }

  const signIn = async (credential: PublicKeyCredential, again = true) => {
    // It works once, whatever comes of it.
    waiting.current = undefined
    setTrouble(undefined)
    setBusy(true)
    try {
      await api.passkeyLogin({ credential: answerOf(credential) })
      await onSignedIn()
    } catch (err) {
      if (isApiError(err) && err.code === 'unknown_passkey') forgetPasskey(window.location.hostname, credential.id)
      setTrouble(passkeyTrouble(err))
      setBusy(false)
      if (again) setRound((r) => r + 1)
    }
  }

  const suggest = useEffectEvent(async () => {
    if (!(await suggestsPasskeys())) return
    const began = Date.now()
    try {
      const credential = await question(true)
      if (credential) await signIn(credential, Date.now() - began > AT_ONCE)
    } catch (err) {
      // Nobody asked for anything yet: that it cannot be suggested is not said.
      if (err instanceof DOMException && err.name === 'NotAllowedError' && Date.now() - began > AT_ONCE) setRound((r) => r + 1)
    }
  })

  useEffect(() => {
    if (!works) return
    const first = setTimeout(() => void suggest())
    const renew = () => {
      if (document.visibilityState === 'visible' && waiting.current && Date.now() - waiting.current.at > FRESH) setRound((r) => r + 1)
    }
    const timer = setInterval(renew, 30_000)
    document.addEventListener('visibilitychange', renew)
    return () => {
      clearTimeout(first)
      clearInterval(timer)
      document.removeEventListener('visibilitychange', renew)
      asking.current?.abort()
    }
  }, [works, round])

  const press = async () => {
    if (busy) return
    setBusy(true)
    setTrouble(undefined)
    try {
      const credential = await question(false)
      if (credential) return await signIn(credential)
    } catch (err) {
      if (!isCancelled(err)) setTrouble(passkeyTrouble(err))
    }
    setBusy(false)
    setRound((r) => r + 1)
  }

  return { works, busy, trouble, press }
}

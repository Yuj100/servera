import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, isApiError } from '@/lib/api'
import { challengeFrom } from '@/lib/challenge'
import { giveFocusBack } from '@/lib/focus'
import { noIdentity, type Proof } from '@/lib/identity'
import { answerOf, askPasskey, forgetPasskey, passkeysWorkHere } from '@/lib/passkeys'
import { keys, meQuery } from '@/lib/queries'

/** The person closed the browser's question: nothing happened, and nothing is said. */
class Left extends Error {}

/**
 * A step that has to be confirmed (ADR 0130): `go` asks the browser for a passkey where the account has one
 * that works here, and goes on by itself; else, or when the person wants it, the password and code go with
 * the request. `run` sends it with what confirms it. Its dialog draws Confirm over its buttons and OtherWay
 * under them. `password`: the step changes a way into the account, and takes nothing else.
 */
export function useConfirmed<T, V = void>({ password, run, onSuccess }: { password?: boolean; run: (proof: Proof, what: V) => Promise<T>; onSuccess?: (done: T) => unknown }) {
  const me = useQuery(meQuery)
  const qc = useQueryClient()
  const [identity, setIdentity] = useState(noIdentity)
  const [byPassword, setByPassword] = useState(false)
  const [challenge] = useState(() => challengeFrom(api.passkeyConfirmOptions))
  const question = useRef<AbortController>(undefined)
  const possible = !password && !!me.data?.user.confirmsWithPasskey && passkeysWorkHere(window.location.origin)
  const passkey = possible && !byPassword

  /** The challenge, there before it is needed. Where the account has no passkey here any more, the password is asked for. */
  const prepare = useCallback(async () => {
    try {
      return await challenge.get()
    } catch (err) {
      if (isApiError(err) && err.status === 409) void qc.invalidateQueries({ queryKey: keys.me })
      throw err
    }
  }, [challenge, qc])

  const ask = async () => {
    question.current?.abort()
    const mine = new AbortController()
    question.current = mine
    const credential = await askPasskey(await prepare(), mine.signal)
    if (!credential) throw new Left()
    challenge.spent()
    return credential
  }

  const { mutate, reset, ...step } = useMutation({
    mutationFn: async (what: V) => {
      if (!passkey) return run(identity, what)
      const credential = await ask()
      try {
        return await run({ passkey: answerOf(credential) }, what)
      } catch (err) {
        if (isApiError(err) && err.code === 'passkey_removed') {
          forgetPasskey(window.location.hostname, credential.id)
          void qc.invalidateQueries({ queryKey: keys.me })
        }
        // The next press asks at once again.
        void prepare().catch(() => {})
        throw err
      }
    },
    // Confirm shows a failure itself.
    meta: { silent: true },
    onSuccess,
  })

  // The button is off while the browser asks, and loses the keyboard with that: whoever pressed it with a key,
  // and closed the question, goes on from there.
  const pressed = useRef<Element>(null)
  const go = (what: V) => {
    pressed.current = document.activeElement
    mutate(what)
  }
  useEffect(() => {
    const at = pressed.current
    if (step.isError && at instanceof HTMLElement && at.isConnected && document.activeElement === document.body) giveFocusBack(at)
  }, [step.isError])

  /** Its dialog closed: nothing typed stays, and the browser's question goes with it. */
  const leave = useCallback(() => {
    question.current?.abort()
    setIdentity(noIdentity)
    setByPassword(false)
    reset()
  }, [reset])

  return {
    go,
    reset,
    isPending: step.isPending,
    isSuccess: step.isSuccess,
    data: step.data,
    /** What Confirm and OtherWay need. */
    confirm: {
      possible,
      passkey,
      identity,
      error: step.error instanceof Left ? null : step.error,
      type: (v: typeof noIdentity) => {
        setIdentity(v)
        if (step.isError) reset()
      },
      other: () => {
        question.current?.abort()
        if (!step.isPending) reset()
        setByPassword(passkey)
      },
      challenge,
      prepare,
      leave,
    },
  }
}

export type Confirming = ReturnType<typeof useConfirmed>['confirm']

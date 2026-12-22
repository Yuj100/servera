import { useMutation } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useState } from 'react'
import { errorMessage } from '@/lib/api'
import type { ChannelProblem } from '@/lib/types'

/** How long the form says that the test arrived, before it goes. */
const SEEN = 1100

/**
 * Saving that tries it first: a test goes out with the settings as typed, and they are kept once it
 * arrived. Why it did not is told in the form, where it can be overruled ("Save Anyway").
 */
export function useTested<T>({
  test,
  save,
  onSaved,
  goesOn,
}: {
  test: () => Promise<{ error: string; problem: ChannelProblem | null }>
  save: (tested: boolean) => Promise<T>
  onSaved: (saved: T) => void
  /** There is more to show after it (a secret, say): it leads there at once. */
  goesOn?: (saved: T) => boolean
}) {
  /** What went wrong, and the other side's own answer. */
  const [problem, setProblem] = useState<{ is: ChannelProblem; raw: string } | null>(null)
  const [arrived, setArrived] = useState<{ saved: T } | null>(null)
  const run = useMutation({
    mutationFn: async (how: 'test' | 'anyway' | 'plain'): Promise<{ saved: T } | { problem: ChannelProblem; raw: string }> => {
      if (how === 'test') {
        const r = await test()
        if (r.error) return { problem: r.problem ?? { summary: r.error }, raw: r.error }
      }
      return { saved: await save(how === 'test') }
    },
    meta: { silent: true }, // shown in the form
    onSuccess: (r, how) => {
      if ('problem' in r) return setProblem({ is: r.problem, raw: r.raw })
      setProblem(null)
      if (how === 'test' && !goesOn?.(r.saved)) setArrived({ saved: r.saved })
      else onSaved(r.saved)
    },
    onError: (e) => setProblem({ is: { summary: errorMessage(e) }, raw: '' }),
  })

  // A moment to see that it arrived; whoever closes the form in that moment is told right away.
  const tell = useEffectEvent(onSaved)
  useEffect(() => {
    if (!arrived) return
    let told = false
    const once = () => {
      if (!told) tell(arrived.saved)
      told = true
    }
    const t = setTimeout(once, SEEN)
    return () => {
      clearTimeout(t)
      once()
    }
  }, [arrived])

  return { problem, clear: () => setProblem(null), arrived: !!arrived, busy: run.isPending, run: run.mutate }
}

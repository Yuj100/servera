// Whether anybody answers. What is on the screen was true when it was read; once nobody answers, nothing
// on it says how things are now, and the bar and every dot say so within seconds (ADR 0101).
import { useSyncExternalStore } from 'react'

/** Asked of when a question got no answer: public, and cheap for the server. */
const PROBE = '/api/v1/setup'
/** Between the first silence and asking whether it is one: a single lost answer is not worth a word. */
const DOUBT_MS = 700
/** A question that waits this long, while nothing else is answered either, is a silence too. */
const LATE_MS = 10_000
const PATIENCE_MS = 5000
const AGAIN_MS = 3000

let away = false
let answeredAt = Date.now()
let asking: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()

function turn(to: boolean) {
  if (away === to) return
  away = to
  for (const l of [...listeners]) l()
}

/** Only what stands in front of Servera says these without a reason of Servera's own. */
export const isSilence = (status: number) => [502, 503, 504].includes(status)

/** Servera said something, whatever it was. */
export function answered() {
  answeredAt = Date.now()
  clearTimeout(asking)
  asking = undefined
  turn(false)
}

/** A question got no answer, or a stream broke: it is asked once more before anything is said, and then until there is one. */
export function unanswered(after = DOUBT_MS) {
  asking ??= setTimeout(probe, after)
}

async function probe() {
  // Nobody looks: it is asked again when somebody does.
  if (document.hidden) return again(AGAIN_MS)
  const asked = Date.now()
  try {
    const r = await fetch(PROBE, { cache: 'no-store', signal: AbortSignal.timeout(PATIENCE_MS) })
    if (!isSilence(r.status)) return answered()
  } catch {
    // Nobody there.
  }
  // Something else was answered meanwhile.
  if (answeredAt > asked) return
  turn(true)
  again(AGAIN_MS)
}

function again(after: number) {
  asking = setTimeout(probe, after)
}

/** Watches one question for its answer; call what it gives once it has one, or none. */
export function waiting(): () => void {
  const asked = Date.now()
  const late = setTimeout(() => answeredAt <= asked && unanswered(0), LATE_MS)
  return () => clearTimeout(late)
}

export const nobodyAnswers = () => away
export const lastAnswer = () => answeredAt

export function onAnswering(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

/** Nobody answers now: what was read before says nothing about how things are. */
export const useAway = () => useSyncExternalStore(onAnswering, nobodyAnswers)

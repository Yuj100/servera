// One press, from the button to how it ended (ADR 0129): it is done once, whatever happens on the way.
import { errorMessage, isApiError } from '@/lib/api'
import type { ExtensionPress, PressOrder, ViewPlace } from '@/lib/extensions'
import { isSilence } from '@/lib/answers'

export type Outcome =
  | { is: 'done'; say?: string; open?: ViewPlace }
  /** Nothing came of it. `fields` are the answers it is about. */
  | { is: 'failed'; say?: string; fields?: Record<string, string> }
  /** Nobody can say what came of it. */
  | { is: 'unknown'; say: string }
  /** The page says something else by now: nothing was done. */
  | { is: 'changed' }
  /** Servera could not be asked. The same order can be sent again and is still one press. */
  | { is: 'unsent'; say: string }

export const NOT_TAKEN = 'It is not answering. Nothing was done.'
export const UNKNOWN = 'It did not say whether it finished.'

/** How often an order nobody answered is sent again, and what lies between. */
const AGAIN_MS = [500, 1500, 4000]
/** For how long the result is asked for while nobody answers: as long as Servera takes to start again. */
const PATIENCE_MS = 90_000

const silent = (e: unknown) => isApiError(e) && (e.status === 0 || isSilence(e.status))

/** The answers that were refused, by field. */
function wrongFields(body: unknown): Record<string, string> | undefined {
  const fields = body && typeof body === 'object' && 'fields' in body ? body.fields : undefined
  return fields && typeof fields === 'object' && Object.keys(fields).length > 0 ? (fields as Record<string, string>) : undefined
}

export interface Line {
  send: (order: PressOrder) => Promise<ExtensionPress>
  /** Answers when something happened to it, or after a while. */
  ask: (press: string) => Promise<ExtensionPress>
  wait: (ms: number) => Promise<unknown>
  now: () => number
}

export async function carryOut(order: PressOrder, { send, ask, wait, now }: Line): Promise<Outcome> {
  let press: ExtensionPress
  for (let sent = 0; ; sent++) {
    try {
      press = await send(order)
      break
    } catch (e) {
      if (silent(e) && sent < AGAIN_MS.length) {
        await wait(AGAIN_MS[sent])
        continue
      }
      if (silent(e)) return { is: 'unsent', say: errorMessage(e) }
      if (isApiError(e) && e.status === 409 && e.code === 'changed') return { is: 'changed' }
      const fields = isApiError(e) ? wrongFields(e.body) : undefined
      return { is: 'failed', fields, say: fields ? undefined : errorMessage(e) }
    }
  }
  let heard = now()
  for (;;) {
    const end = outcomeOf(press)
    if (end) return end
    const asked = now()
    try {
      press = await ask(press.id)
      heard = now()
    } catch (e) {
      // It has the order. That nobody can be asked about it now does not mean that nothing was done.
      if (!silent(e) || now() - heard > PATIENCE_MS) return { is: 'unknown', say: UNKNOWN }
      await wait(2000)
      continue
    }
    // An answer that comes at once and says nothing new is not asked for in a circle.
    if (!outcomeOf(press) && now() - asked < 1000) await wait(1000)
  }
}

function outcomeOf(p: ExtensionPress): Outcome | undefined {
  switch (p.state) {
    case 'waiting':
    case 'taken':
      return undefined
    case 'done':
      return { is: 'done', say: p.say || undefined, open: p.open }
    case 'failed': {
      const fields = wrongFields(p)
      return { is: 'failed', fields, say: p.say || (fields ? undefined : 'It could not do this') }
    }
    case 'not-taken':
      return { is: 'failed', say: NOT_TAKEN }
  }
  return { is: 'unknown', say: UNKNOWN }
}

/** A key for one press. Without HTTPS a browser has no `randomUUID`. */
export function newKey(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const hex = Array.from(b, (n) => n.toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

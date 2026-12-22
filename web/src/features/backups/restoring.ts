import { ApiError, isApiError } from '@/lib/api'
import type { RecoveryInfo } from '@/lib/types'

export type Restore = NonNullable<RecoveryInfo['restore']>

/** The answer did not come through; what was asked for goes on all the same. */
const wasCut = (err: unknown) => isApiError(err) && (err.status === 0 || err.status >= 500)

const pause = (ms: number) => new Promise<void>((r) => setTimeout(r, ms))

/** How long one waits to hear whether a restore began whose answer was cut off. */
const PATIENCE = 120_000

/**
 * Begins a restore and follows it by the server's word to its end. No request stays open meanwhile: a
 * browser sends one again by itself when its connection breaks, and data would be put back a second time,
 * over what was written since. `before` is when the restore before this one started.
 */
export async function follow(begin: () => Promise<unknown>, last: () => Promise<Restore | undefined>, before: string | undefined): Promise<Restore> {
  const ask = async (until: number) => {
    for (;;) {
      try {
        return await last()
      } catch (err) {
        if (!wasCut(err) || Date.now() > until) throw err
        await pause(3000)
      }
    }
  }
  try {
    await begin()
  } catch (err) {
    if (!wasCut(err)) throw err
    const now = await ask(Date.now() + PATIENCE).catch(() => undefined)
    if (!now || now.startedAt === before) throw err
  }
  for (;; await pause(2000)) {
    const now = await ask(Infinity)
    // It is held in memory: one that is not known any more ended with the Servera that did it.
    if (!now || now.startedAt === before) throw new ApiError(409, 'Servera restarted while the data was being restored: restore it again')
    if (now.error) throw new ApiError(409, now.error)
    if (now.finishedAt) return now
  }
}

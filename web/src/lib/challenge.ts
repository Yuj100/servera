type Options = Record<string, unknown>

/** The server takes an answer for five minutes. A challenge this old is changed for a new one, so whoever starts to answer has three. */
export const FRESH = 2 * 60_000

/**
 * The server's challenge for a passkey, asked for before it is needed: Safari shows its question only on the
 * press itself, and not after a trip to the server.
 */
export function challengeFrom(ask: () => Promise<{ publicKey?: unknown }>) {
  let waits: { options: Promise<Options>; at: number } | undefined
  const old = () => !!waits && Date.now() - waits.at > FRESH
  return {
    /** The one that waits, or a new one where there is none or it is old. */
    get(): Promise<Options> {
      if (waits && !old()) return waits.options
      const mine = { at: Date.now(), options: ask().then((o) => o.publicKey as Options) }
      waits = mine
      // One that did not come is asked for again.
      mine.options.catch(() => {
        if (waits === mine) waits = undefined
      })
      return mine.options
    },
    /** It was answered. It works once, whatever came of it. */
    spent() {
      waits = undefined
    },
    old,
  }
}

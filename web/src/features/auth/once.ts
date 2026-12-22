/**
 * Does one thing at a time: asked again while it is under way, it does nothing. A mutation tells the page
 * that it began a moment later, and the second click of a double click can come before that: a terminal
 * would be let in twice, and the second answer would say that its code has expired.
 */
export function once() {
  let busy = false
  return async (run: () => Promise<unknown>) => {
    if (busy) return
    busy = true
    try {
      await run()
    } catch {
      // Whoever began it says what went wrong.
    } finally {
      busy = false
    }
  }
}

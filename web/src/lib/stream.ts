// A stream of the server's, held only while somebody looks. A browser gives one host six connections over
// plain HTTP, for all tabs together, and a stream keeps one: tabs that nobody sees, or a page that was
// left, would stop every request of the one in front.
import { onAnswering, nobodyAnswers, unanswered } from './answers'

/** A stream the server refused is asked for again after this long. */
const REFUSED_MS = 15_000

/**
 * Opens it, and again whenever the page is looked at after it was not. `listen` gets each new one;
 * `on.open` hears since when it may have missed nothing, where it was not the first. What it returns ends it.
 */
export function openStream(url: string, listen: (es: EventSource) => void, on: { open?: (missedUntil?: number) => void; broken?: (refused: boolean) => void } = {}): () => void {
  let es: EventSource | undefined
  let retry: ReturnType<typeof setTimeout> | undefined
  let missed = false

  const close = () => {
    clearTimeout(retry)
    retry = undefined
    es?.close()
    es = undefined
  }
  const open = () => {
    if (es) return
    if (document.hidden) {
      missed = true
      return
    }
    clearTimeout(retry)
    const mine = new EventSource(url, { withCredentials: true })
    // What is read from now on is told of; after a break, only what is read once it is back.
    let until = Date.now()
    es = mine
    mine.onopen = () => {
      on.open?.(missed ? until : undefined)
      missed = false
    }
    mine.onerror = () => {
      if (es !== mine) return
      missed = true
      until = Infinity
      // Nobody may be there any more: that is found out now, not with the next question.
      unanswered()
      // The browser comes back by itself unless it was refused.
      const refused = mine.readyState === EventSource.CLOSED
      if (refused) {
        close()
        retry = setTimeout(open, REFUSED_MS)
      }
      on.broken?.(refused)
    }
    listen(mine)
  }
  const leave = () => {
    if (!es && !retry) return
    missed = true
    close()
  }
  const look = () => (document.hidden ? leave() : open())
  const back = () => !nobodyAnswers() && open()

  document.addEventListener('visibilitychange', look)
  window.addEventListener('pagehide', leave)
  window.addEventListener('pageshow', open)
  const stopHearing = onAnswering(back)
  open()
  return () => {
    document.removeEventListener('visibilitychange', look)
    window.removeEventListener('pagehide', leave)
    window.removeEventListener('pageshow', open)
    stopHearing()
    close()
  }
}

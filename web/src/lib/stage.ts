// Opening a project comes closer to its card, and closing it goes back to the card: the map on the
// projects page and the canvas are one picture, so they share one view transition name. Only one
// element of a page may carry it, so it is given to the card just before the transition starts.

import { still } from './motion'

const NAME = 'project-stage'
let last: string | undefined

/** The project whose card the canvas goes back to. */
export const lastStage = () => last

/** The style of what shows a project: the canvas, or the card of the project just left. */
export const stageStyle = (on = true) => (on ? { viewTransitionName: NAME } : undefined)

interface At {
  pathname: string
  search?: { env?: string; service?: string; volume?: string }
}

/** The project whose map is shown there; what is open over the map is no picture of its card. */
const projectIn = (at: At | undefined) => (at?.search?.service || at?.search?.volume ? undefined : /^\/projects\/([^/]+)\/?$/.exec(at?.pathname ?? '')?.[1])

let left: string | undefined
/** The project somebody came home from, by whatever way; none when they came from elsewhere. */
export const leftProject = () => left
export function noteLeaving({ fromLocation, toLocation }: { fromLocation?: { pathname: string }; toLocation: { pathname: string } }) {
  if (fromLocation?.pathname === toLocation.pathname) return
  left = toLocation.pathname === '/' ? /^\/projects\/([^/]+)/.exec(fromLocation?.pathname ?? '')?.[1] : undefined
}

/** The types of a navigation's view transition; false is no transition. */
export function stageTransition({ fromLocation, toLocation }: { fromLocation?: At; toLocation: At }): string[] | false {
  if (still()) return false
  const opening = fromLocation?.pathname === '/' ? projectIn(toLocation) : undefined
  const closing = toLocation.pathname === '/' ? projectIn(fromLocation) : undefined
  if (opening) {
    last = opening
    document.querySelectorAll<HTMLElement>('[data-stage]').forEach((el) => {
      el.style.viewTransitionName = el.dataset.stage === opening ? NAME : ''
    })
    return ['project-open']
  }
  if (closing) {
    last = closing
    return ['project-close']
  }
  return false
}

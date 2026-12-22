import { useEffectEvent, useLayoutEffect, useSyncExternalStore } from 'react'

// On a phone one arrow leads back, and it stands in the bar (experience.md, "One frame"). What has a
// way back of its own, as a deployment over its list, gives it to that arrow for as long as it is there.

type Way = () => void
let ways: Way[] = []
const listeners = new Set<() => void>()
const change = (next: Way[]) => {
  ways = next
  listeners.forEach((tell) => tell())
}
const subscribe = (tell: () => void) => {
  listeners.add(tell)
  return () => void listeners.delete(tell)
}

/** While it is there, the arrow of the bar goes this way: the last thing that came goes first. */
export function useWayBack(go: Way) {
  const back = useEffectEvent(go)
  useLayoutEffect(() => {
    const way = () => back()
    change([...ways, way])
    return () => change(ways.filter((w) => w !== way))
  }, [])
}

/** The way the bar's arrow goes, before the one of the bar itself. */
export const useNearestWay = () => useSyncExternalStore(subscribe, () => ways.at(-1))

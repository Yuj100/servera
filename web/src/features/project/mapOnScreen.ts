/** What the map can do while nothing lies over it, for the search (features/search). */
interface MapActs {
  showAll: () => void
  /** Only for who may move its cards. */
  arrange?: () => void
}

let acts: MapActs | undefined

export const mapOnScreen = () => acts

/** Offers a map's acts, until what this returns is called. */
export function offerMap(own: MapActs) {
  acts = own
  return () => {
    if (acts === own) acts = undefined
  }
}

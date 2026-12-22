import { createContext } from 'react'

/** What the cards of a map open, and where each has its page, for a new tab. */
export interface MapDoings {
  open: (serviceId: string) => void
  openVolume: (volumeId: string) => void
  href: (serviceId: string) => string
  /** There are so many cards that each is drawn a little plainer. */
  many: boolean
}

export const MapContext = createContext<MapDoings>({ open: () => {}, openVolume: () => {}, href: () => '', many: false })

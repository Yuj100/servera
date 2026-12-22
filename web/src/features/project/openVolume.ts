import { createContext } from 'react'

/** Opens a volume from the strip under its service's card. */
export const OpenVolume = createContext<(id: string) => void>(() => {})

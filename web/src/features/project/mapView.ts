import { still } from '@/lib/motion'

// How the map is looked at: what fits it to the window, how near it is, and zooming by hand.

/** Moves of the map take this long, or none at all for those who asked for less motion. */
export const glide = (ms: number) => (still() ? 0 : ms)

/** Clear of the bar above and of what stands at the foot, which on a phone are the places too. */
export function fitting() {
  const phone = window.matchMedia('(max-width: 47.99rem)').matches
  return { maxZoom: 1, padding: { top: '88px', bottom: phone ? '136px' : '96px', x: phone ? '16px' : '6%' } } as const
}

/** From here on a card is smaller than a finger. */
export const AWAY = 0.3

/** How much a card says (index.css, "The map"). */
export const distanceOf = (zoom: number) =>
  zoom >= 0.8 ? 'near' : zoom >= 0.55 ? 'middle' : zoom >= 0.42 ? 'far' : zoom >= AWAY ? 'further' : zoom >= 0.22 ? 'names' : 'away'

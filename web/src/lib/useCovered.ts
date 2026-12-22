import { useEffect, useState } from 'react'

/** Less than this is a browser's own bar, which comes and goes. */
const KEYBOARD = 120

/**
 * How much of the window's foot a touch screen's keyboard lies over. Nothing where the page gives way
 * to it by itself (index.html asks for that; Safari does not do it).
 */
export function useCovered(): number {
  const [covered, setCovered] = useState(0)
  useEffect(() => {
    const seen = window.visualViewport
    if (!seen || !window.matchMedia('(pointer: coarse)').matches) return
    const measure = () => {
      const under = Math.round(window.innerHeight - seen.height - seen.offsetTop)
      // Pinching makes it smaller too.
      setCovered(seen.scale === 1 && under > KEYBOARD ? under : 0)
    }
    measure()
    seen.addEventListener('resize', measure)
    seen.addEventListener('scroll', measure)
    return () => {
      seen.removeEventListener('resize', measure)
      seen.removeEventListener('scroll', measure)
    }
  }, [])
  return covered
}

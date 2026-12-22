import { useEffect, useState } from 'react'
import { useAway } from './answers'

/** The time now, read again every `every` ms for what counts or ages on the screen; null stands still. */
export function useNow(every: number | null): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (every === null) return
    const t = setInterval(() => setNow(Date.now()), every)
    return () => clearInterval(t)
  }, [every])
  return now
}

/** The same for what is under way at Servera: it stands still while nobody can say that it goes on. */
export function useRunning(every: number | null): number {
  const away = useAway()
  return useNow(away ? null : every)
}

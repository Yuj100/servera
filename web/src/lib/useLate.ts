import { useEffect, useState } from 'react'

/** Whether something has been waited for longer than `ms`: what is quicker than that says nothing. */
export function useLate(waiting: boolean, ms: number): boolean {
  const [late, setLate] = useState(false)
  useEffect(() => {
    if (!waiting) return
    const t = setTimeout(() => setLate(true), ms)
    return () => {
      clearTimeout(t)
      setLate(false)
    }
  }, [waiting, ms])
  return waiting && late
}

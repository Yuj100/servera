import { useState } from 'react'

export type Shape = 'tree' | 'table'

/** How a person reads documents here: kept in this browser, for what is browsed and what is asked. */
export function useShape(serviceId: string): [Shape, (s: Shape) => void] {
  const key = `servera.db-shape.${serviceId}`
  const [shape, setShape] = useState<Shape>(() => (localStorage.getItem(key) === 'table' ? 'table' : 'tree'))
  return [
    shape,
    (s) => {
      localStorage.setItem(key, s)
      setShape(s)
    },
  ]
}

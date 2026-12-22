import { useState } from 'react'

/**
 * Why a query that has no answer yet failed. It stays while the query tries again by itself, so that
 * a page does not blink between its error and its waiting shape.
 */
export function useFailure<E>({ data, error }: { data: unknown; error: E | null }): E | null {
  const [last, setLast] = useState<E | null>(null)
  if (error && error !== last) setLast(error)
  return data === undefined ? (error ?? last) : null
}

import { useState } from 'react'

interface Asked<E> {
  data: unknown
  error: E | null
}

/** Why there is no answer: what went wrong last, also while it is asked again. */
export const keptFailure = <E>(last: E | null, { data, error }: Asked<E>): E | null => (data === undefined ? (error ?? last) : null)

/**
 * Why a query that has no answer yet failed. It stays while the query tries again by itself, so that
 * a page does not blink between its error and its waiting shape.
 */
export function useFailure<E>(query: Asked<E>): E | null {
  const [last, setLast] = useState<E | null>(null)
  if (query.error && query.error !== last) setLast(query.error)
  return keptFailure(last, query)
}

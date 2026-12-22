import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { passkeysWorkHere } from '@/lib/passkeys'
import { keys } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'

/** The account's passkeys. */
export function usePasskeys() {
  const q = useQuery({ queryKey: keys.passkeys, queryFn: api.passkeys })
  const failure = useFailure(q)
  /** Whether one can be made in this browser, on this page. */
  const canAdd = passkeysWorkHere(q.data?.origin)
  return { ...q, failure, canAdd, list: q.data?.passkeys ?? [] }
}

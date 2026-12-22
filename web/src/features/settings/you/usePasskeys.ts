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
  const list = q.data?.passkeys ?? []
  return { ...q, failure, canAdd, list, /** Where there are none and none can be made, as at a bare IP address, there is nothing to show. */ shown: canAdd || list.length > 0 }
}

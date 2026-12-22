import { useMutation, useQueryClient } from '@tanstack/react-query'
import { keys } from '@/lib/queries'
import type { Domain } from '@/lib/types'
import { useSettings } from './useSettings'

/** Puts what the server answered for a domain into the list; the service's card follows. */
function useDomainAnswer(): (fresh: Domain) => void {
  const { ctx } = useSettings()
  const qc = useQueryClient()
  const { id } = ctx.node.service
  const env = ctx.environment.id
  return (fresh) => {
    qc.setQueryData<Domain[]>(keys.domains(id, env), (list) => list?.map((d) => (d.id === fresh.id ? fresh : d)))
    void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, env) })
  }
}

/** One change to a domain that answers with the domain as it is then. */
export function useDomainChange<V = void>(mutationFn: (v: V) => Promise<Domain>, { silent = false } = {}) {
  return useMutation({ mutationFn, meta: { silent }, onSuccess: useDomainAnswer() })
}

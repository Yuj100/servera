import { useCallback, useMemo, useState } from 'react'
import { Page } from '@/components/Page'
import { useDiscardSome, usePatchVariables, useServiceChanges, useSetPublicVariables, useVariables } from '@/lib/queries'
import type { VariablesPatch } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { sharedIn, type VariableList } from '../variables/model'
import { Variables } from '../variables/Variables'
import type { ServiceContext } from './ServicePage'

/** A service's variables, a place of its own. */
export function VariablesTab({ ctx }: { ctx: ServiceContext }) {
  const { projectId, environment, node, markPending } = ctx
  const serviceId = node.service.id
  const q = useVariables(serviceId, environment.id)
  const changes = useServiceChanges(serviceId, environment.id, true)
  const { mutateAsync: patch } = usePatchVariables(serviceId, environment.id, { silent: true })
  const { mutateAsync: discard } = useDiscardSome(projectId, environment.id)
  const { mutate: setPublic } = useSetPublicVariables(serviceId)
  const deployed = !!changes.data?.deploymentId

  // One that is put back comes into the list and leaves the changes in two answers: its row stays until both are here.
  const deleted = useMemo(() => (changes.data?.variables ?? []).filter((c) => c.change === 'removed'), [changes.data])
  const [kept, setKept] = useState(deleted)
  if (kept !== deleted && !q.isFetching && !changes.isFetching) setKept(deleted)

  // Both at once, so that nothing is added to the list after it is shown.
  const known = !changes.isPending
  const list = useMemo<VariableList | undefined>(() => {
    if (!q.data || !known) return undefined
    const { variables, resolved, sealed, provided, extensions, warnings, public: isPublic } = q.data
    const here = new Set(variables.map((v) => v.key))
    const waiting = [...kept, ...(changes.data?.variables ?? [])].filter((c) => c.change !== 'removed' || !here.has(c.key))
    return { variables, resolved, unreadable: sealed, provided, extensions, shared: sharedIn(q.data), public: isPublic, warnings, changes: Object.fromEntries(waiting.map((c) => [c.key, c])) }
  }, [q.data, changes.data, known, kept])

  const failure = useFailure(q)
  const { refetch } = q
  const { refetch: refetchChanges } = changes
  const settled = useCallback(() => Promise.all([refetch({ cancelRefetch: false }), refetchChanges({ cancelRefetch: false })]), [refetch, refetchChanges])
  const send = useCallback(
    async (p: VariablesPatch) => {
      await patch(p)
      // With nothing deployed there is nothing the server can compare with: the page says that it waits.
      if (!deployed) markPending()
    },
    [patch, deployed, markPending],
  )
  const putBack = useCallback(
    async (key: string) => {
      await discard({ serviceId, keys: [key] })
      await settled()
    },
    [discard, serviceId, settled],
  )

  return (
    <Page>
      <h1 className="sr-only">Variables</h1>
      <Variables
        key={`${serviceId}.${environment.id}`}
        scope={{ projectId, environmentId: environment.id, serviceId }}
        list={list}
        error={failure}
        onRetry={() => q.refetch()}
        deployed={deployed}
        send={send}
        settled={settled}
        putBack={changes.data?.variablesRestorable ? putBack : undefined}
        setPublic={(name, isPublic) => setPublic({ names: [name], isPublic })}
      />
    </Page>
  )
}

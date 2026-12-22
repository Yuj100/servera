import { useCallback, useMemo } from 'react'
import { Page } from '@/components/Page'
import { useDiscardSome, usePatchVariables, useServiceChanges, useVariables } from '@/lib/queries'
import type { VariablesPatch } from '@/lib/types'
import type { VariableList } from '../variables/model'
import { Variables } from '../variables/Variables'
import type { ServiceContext } from './ServicePage'

/** A service's variables, a place of its own. */
export function VariablesTab({ ctx }: { ctx: ServiceContext }) {
  return (
    <Page>
      <h1 className="sr-only">Variables</h1>
      <ServiceVariables ctx={ctx} />
    </Page>
  )
}

/** The list alone, for a page that holds more than it. */
export function ServiceVariables({ ctx }: { ctx: ServiceContext }) {
  const { projectId, environment, node, markPending } = ctx
  const serviceId = node.service.id
  const q = useVariables(serviceId, environment.id)
  const changes = useServiceChanges(serviceId, environment.id, true)
  const { mutateAsync: patch } = usePatchVariables(serviceId, environment.id, { silent: true })
  const { mutateAsync: discard } = useDiscardSome(projectId, environment.id)
  const deployed = !!changes.data?.deploymentId

  // Both at once, so that nothing is added to the list after it is shown.
  const known = !changes.isPending
  const list = useMemo<VariableList | undefined>(
    () =>
      q.data && known
        ? {
            variables: q.data.variables,
            resolved: q.data.resolved,
            unreadable: q.data.sealed,
            provided: q.data.provided,
            warnings: q.data.warnings,
            changes: Object.fromEntries((changes.data?.variables ?? []).map((c) => [c.key, c])),
          }
        : undefined,
    [q.data, changes.data, known],
  )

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
    <Variables
      key={`${serviceId}.${environment.id}`}
      scope={{ projectId, environmentId: environment.id, serviceId }}
      list={list}
      error={q.error}
      onRetry={() => void q.refetch()}
      deployed={deployed}
      send={send}
      settled={settled}
      putBack={changes.data?.variablesRestorable ? putBack : undefined}
    />
  )
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Spinner } from '@/components/ui/Spinner'
import { ApiError, api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import { isInProgress } from '@/lib/status'
import { useIsProjectAdmin } from '@/lib/workspace'
import { SettingRow } from './fields'
import { useSettings } from './useSettings'

/** A new password for a database, set in it and in every service that uses it. */
export function PasswordRow() {
  const { ctx } = useSettings()
  const { service, deployment } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const admin = useIsProjectAdmin(ctx.projectId)
  const [asking, setAsking] = useState(false)
  const key = keys.passwordRotation(service.id, env)
  const { data: last } = useQuery({
    queryKey: key,
    // It remembers the last one until Servera restarts; without one it answers 404.
    queryFn: () => api.passwordRotation(service.id, env).catch((e: unknown) => (e instanceof ApiError && e.status === 404 ? null : Promise.reject(e))),
    refetchInterval: (q) => (q.state.data?.status === 'running' ? 1500 : false),
  })
  const reset = useMutation({
    mutationFn: () => api.resetDatabasePassword(service.id, env),
    meta: { silent: true },
    onSuccess: (started) => qc.setQueryData(key, started),
    onSettled: () => setAsking(false),
  })
  const running = last?.status === 'running'
  const state = deployment?.status ?? ''
  if (!admin && !running) return null
  return (
    <>
      <SettingRow
        id="password"
        title="Password"
        note={running ? last.steps?.at(-1) : last?.status === 'failed' ? `The last reset failed: ${last.error || 'no reason was given'}` : undefined}
        tone={last?.status === 'failed' ? 'danger' : undefined}
        problem={reset.error ? errorMessage(reset.error) : undefined}
        value={
          running ? (
            <span className="flex items-center gap-2">
              <Spinner className="size-3.5" />
              Resetting…
            </span>
          ) : state !== 'active' && !isInProgress(state) ? (
            admin && 'Only while it runs'
          ) : (
            last?.status === 'succeeded' && `Changed ${relativeTime(last.finishedAt ?? last.startedAt)}`
          )
        }
      >
        {!running && admin && (
          <Button size="sm" disabled={state !== 'active'} onClick={() => setAsking(true)}>
            Reset…
          </Button>
        )}
      </SettingRow>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Reset the Password of ${service.name}?`}
        description="The services that use it are deployed again with the new one. Open connections stay; new ones fail until then, usually for less than a minute."
        confirmLabel="Reset Password"
        loading={reset.isPending}
        onConfirm={() => reset.mutate()}
      />
    </>
  )
}

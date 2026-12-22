import { errorMessage } from '@/lib/api'
import { useDeployChanges } from '@/lib/queries'

/** Deploys what waits, and keeps what did not start, to say it where Deploy was pressed. */
export function useDeployWaiting(projectId: string, environmentId: string, onDeployed?: () => void) {
  const { mutate, isPending, reset, error, data } = useDeployChanges(projectId, environmentId, { silent: true })
  return {
    isPending,
    /** All of it started. */
    started: !isPending && data?.failed.length === 0,
    problems: isPending ? [] : error ? [errorMessage(error)] : (data?.failed ?? []).map((f) => `${f.name}: ${f.error}`),
    forget: reset,
    /** `done` is only for a deploy where everything started. */
    run: (body: { services: string[]; message?: string }, done?: () => void) =>
      mutate(body, {
        onSuccess: ({ deployments, failed }) => {
          if (failed.length === 0) done?.()
          if (deployments.length > 0) onDeployed?.()
        },
      }),
  }
}

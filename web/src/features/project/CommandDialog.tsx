import { useMutation, type UseMutationResult } from '@tanstack/react-query'
import { Button } from '@/components/ui/Button'
import { CodeBlock } from '@/components/ui/CopyField'
import { ErrorState } from '@/components/ui/EmptyState'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { names } from '@/features/railway/whatComes'
import { api, errorMessage } from '@/lib/api'
import type { MigrationEnv, UUID } from '@/lib/types'
import { copies } from './migration'

/**
 * Copies from Dokploy (ADR 0123): its databases are not open to the internet, so a person runs a command
 * on its server, which sends them here. How far it is stands in the steps of the move.
 */
export function CommandDialog({ open, onOpenChange, projectId, env }: { open: boolean; onOpenChange: (open: boolean) => void; projectId: UUID; env: MigrationEnv }) {
  const all = copies(env)
  const failed = all.filter((d) => d.state === 'failed')
  const wanted = failed.length > 0 ? all.filter((d) => failed.some((f) => f.serviceId === d.serviceId)) : all
  // Kept as it was asked for: what is copied meanwhile changes neither the list nor the command.
  const make = useMutation({
    mutationFn: async (list: typeof all) => ({
      ...(await api.migrationCommand(projectId, env.environmentId, { serviceIds: [...new Set(list.map((d) => d.serviceId))] })),
      what: names(list.map((d) => d.name), 5),
    }),
  })
  const change = (next: boolean) => {
    if (!next) make.reset()
    onOpenChange(next)
  }
  const made = make.data
  return (
    <DialogRoot open={open} onOpenChange={change}>
      <DialogContent
        size="lg"
        title={made ? 'Run This on Dokploy’s Server' : 'Copy the Data from Dokploy?'}
        description={
          made
            ? `It sends ${made.what} here. It works once, within the hour.`
            : `Replaces what is in ${names(wanted.map((d) => d.name), 5)} here. A backup of a service that runs is taken first. Nothing changes on Dokploy, and what is written there after the copy stays there.`
        }
      >
        {made && <CodeBlock title="Command" code={made.command} wrap />}
        <DialogFooter>
          {made ? (
            <Button variant="primary" onClick={() => change(false)}>
              Done
            </Button>
          ) : (
            <>
              <DialogCancel />
              <Button variant="primary" loading={make.isPending} onClick={() => make.mutate(wanted)}>
                Make the Command
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

/** The command a switch waits for (ADR 0125): it runs it once, and the rest goes by itself. */
export function SwitchCommandDialog({ open, onOpenChange, command, pauses }: { open: boolean; onOpenChange: (open: boolean) => void; command: UseMutationResult<{ command: string }, Error, void>; pauses: boolean }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent
        size="lg"
        title="Run This on Dokploy’s Server"
        description={`It ${pauses ? 'stops the apps there and ' : ''}sends the data here; the switch then goes on by itself. It works once, within the hour.${pauses ? ' If the switch fails, the apps start again there.' : ''}`}
      >
        {command.data ? (
          <CodeBlock title="Command" code={command.data.command} wrap />
        ) : command.isError ? (
          <ErrorState message={errorMessage(command.error)} onRetry={() => command.mutate()} />
        ) : (
          <SkeletonRows rows={1} />
        )}
        <DialogFooter>
          <Button variant="primary" onClick={() => onOpenChange(false)}>
            Done
          </Button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

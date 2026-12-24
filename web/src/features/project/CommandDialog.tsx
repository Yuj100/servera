import { useMutation, useQueryClient, type UseMutationResult } from '@tanstack/react-query'
import { Button } from '@/components/ui/Button'
import { CodeBlock } from '@/components/ui/CopyField'
import { ErrorState } from '@/components/ui/EmptyState'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { names } from '@/features/railway/whatComes'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { keys } from '@/lib/queries'
import type { MigrationCommand, MigrationEnv, UUID } from '@/lib/types'
import { useNow } from '@/lib/useNow'
import { commandOut, type Copying } from './migration'

/**
 * Copies from Dokploy (ADR 0123): its databases are not open to the internet, so a person runs a command
 * on its server, which sends them here. How far it is stands in the steps of the move.
 */
export function CommandDialog({ open, onOpenChange, projectId, env, data }: { open: boolean; onOpenChange: (open: boolean) => void; projectId: UUID; env: MigrationEnv; data: Copying[] }) {
  const qc = useQueryClient()
  // Kept as it was asked for: what is copied meanwhile changes neither the list nor the command.
  const make = useMutation({
    mutationFn: async (list: Copying[]) => ({
      ...(await api.migrationCommand(projectId, env.environmentId, { serviceIds: [...new Set(list.map((d) => d.serviceId))] })),
      list,
    }),
    // The steps wait for it from now on.
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.migration(projectId) }),
  })
  const change = (next: boolean) => {
    if (!next) make.reset()
    onOpenChange(next)
  }
  const made = make.data
  const now = useNow(made ? 10_000 : null)
  const newer = !!made && replaced(made, env)
  const old = newer || (!!made && now > Date.parse(made.expiresAt) && !commandOut(env, now))
  const list = names((made?.list ?? data).map((d) => d.name), 5)
  return (
    <DialogRoot open={open} onOpenChange={change}>
      <DialogContent
        size="lg"
        title={made ? 'Run This on Dokploy’s Server' : 'Copy the Data from Dokploy?'}
        description={
          newer
            ? NEWER
            : old
              ? 'This command is too old by now.'
              : made
                ? `It sends ${list} here. It works once, within the hour.`
                : `Replaces what is in ${list} here. A backup is taken first. Nothing changes on Dokploy, and what is written there after the copy stays there.${commandOut(env) ? ' The command made earlier stops working.' : ''}`
        }
      >
        {made && !old && <CodeBlock title="Command" code={made.command} wrap />}
        <DialogFooter>
          {made && !old ? (
            <Button variant="primary" onClick={() => change(false)}>
              Done
            </Button>
          ) : (
            <>
              <DialogCancel />
              <Button variant="primary" loading={make.isPending} onClick={() => make.mutate(made?.list ?? data)}>
                {old ? 'Make a New Command' : 'Make the Command'}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

const NEWER = 'A newer command took the place of this one.'

/** Made since, in another tab or by somebody else: only the last one works. */
const replaced = (made: { expiresAt: string }, env: MigrationEnv) => !!env.command && Date.parse(env.command.expiresAt) > Date.parse(made.expiresAt)

/** What writes on there while everything else has moved. */
export function Others({ names: list, className }: { names: string[]; className?: string }) {
  if (list.length === 0) return null
  return (
    <p className={cn('text-pretty text-warning', className)}>
      {names(list, 4)} {list.length > 1 ? 'were' : 'was'} not imported and {list.length > 1 ? 'go' : 'goes'} on running on Dokploy
    </p>
  )
}

/** The command a switch waits for (ADR 0125): it runs it once, and the rest goes by itself. */
export function SwitchCommandDialog({ open, onOpenChange, env, command }: { open: boolean; onOpenChange: (open: boolean) => void; env: MigrationEnv; command: UseMutationResult<MigrationCommand, Error, boolean> }) {
  const made = command.data
  const newer = !!made && replaced(made, env)
  const says = `${env.cutover?.pause ? 'The apps there stop and the data comes here' : 'It sends the data here'}. It works once, within the hour.`
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent
        size="lg"
        title="Run This on Dokploy’s Server"
        description={newer ? NEWER : command.variables ? `${says} The command made earlier stops working.` : says}
      >
        {!newer && <Others names={env.cutover?.others ?? []} className="mb-4 text-body" />}
        {newer ? null : made ? (
          <CodeBlock title="Command" code={made.command} wrap />
        ) : command.isError ? (
          <ErrorState message={errorMessage(command.error)} onRetry={() => command.mutate(command.variables)} />
        ) : (
          <SkeletonRows rows={1} />
        )}
        <DialogFooter>
          {newer ? (
            <>
              <DialogCancel />
              <Button variant="primary" onClick={() => command.mutate(true)}>
                Make a New Command
              </Button>
            </>
          ) : (
            <Button variant="primary" onClick={() => onOpenChange(false)}>
              Done
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}

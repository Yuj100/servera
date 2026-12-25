import type { ReactNode } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CodeBlock } from '@/components/ui/CopyField'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import type { Proof } from '@/lib/identity'
import type { Release, UpgradeInfo, VersionInfo } from '@/lib/types'
import { lastUpgrade, plain } from '@/lib/upgrade'
import { Confirm, OtherWay } from '../Confirm'
import { useConfirmed } from '../useConfirmed'
import { Log } from './Log'
import { NewsList } from './News'

interface Open {
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** A question that has to be confirmed: what will happen, then the act. */
export function UpgradeQuestion({ title, description, label, run, open, onOpenChange }: Open & { title: string; description: ReactNode; label: string; run: (proof: Proof) => Promise<void> }) {
  const step = useConfirmed({ run, onSuccess: () => onOpenChange(false) })
  return (
    <ConfirmDialog open={open} onOpenChange={onOpenChange} title={title} description={description} confirmLabel={label} loading={step.isPending} onConfirm={() => step.go()} under={<OtherWay of={step.confirm} />}>
      <Confirm of={step.confirm} />
    </ConfirmDialog>
  )
}

/** What a release brings, for reading again later. */
export function NewsDialog({ version, releases, open, onOpenChange }: Open & { version: string; releases: Release[] }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={`What’s New in ${plain(version)}`}>
        <NewsList releases={releases} />
      </DialogContent>
    </DialogRoot>
  )
}

/** The commands that do what the button does. */
export function Commands({ v, own, others }: { v: VersionInfo; own: boolean; others: number }) {
  return (
    <div className="flex flex-col gap-3">
      {own && v.command && <CodeBlock wrap title="On the server that runs Servera" code={v.command} />}
      {others > 0 && (
        <CodeBlock
          wrap
          title={`${own ? 'Then on' : 'On'} ${others === 1 ? 'the other server' : 'each other server'}`}
          code={`sudo /opt/servera/upgrade.sh --agent-only --version ${own ? v.latest?.version : v.current}`}
        />
      )}
    </div>
  )
}

export function TerminalDialog({ open, onOpenChange, ...commands }: Open & { v: VersionInfo; own: boolean; others: number }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title="Update from a Terminal" description="It does the same as the button, with the backup first.">
        <Commands {...commands} />
      </DialogContent>
    </DialogRoot>
  )
}

export function LastUpgradeDialog({ u, open, onOpenChange }: Open & { u: UpgradeInfo }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title="Last Update" description={lastUpgrade(u)}>
        {u.status?.log.trim() && <Log text={u.status.log} />}
      </DialogContent>
    </DialogRoot>
  )
}

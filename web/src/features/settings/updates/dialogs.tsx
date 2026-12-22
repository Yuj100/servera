import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { UpdateWindowFields } from '@/components/UpdateWindowFields'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CodeBlock } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { api, errorMessage } from '@/lib/api'
import { noIdentity } from '@/lib/identity'
import { keys } from '@/lib/queries'
import type { Release, UpgradeInfo, VersionInfo } from '@/lib/types'
import { DEFAULT_WINDOW } from '@/lib/updateWindow'
import { lastUpgrade, plain, series } from '@/lib/upgrade'
import { Identity } from '../Identity'
import { Log } from './Log'
import { NewsList } from './News'

interface Open {
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** A question the password answers: what will happen, then the password, then the act. */
export function UpgradeQuestion({ title, description, label, run, open, onOpenChange }: Open & { title: string; description: ReactNode; label: string; run: (password: string, code: string) => Promise<void> }) {
  const [id, setId] = useState(noIdentity)
  const go = useMutation({
    mutationFn: () => run(id.password, id.code),
    meta: { silent: true }, // shown in the dialog
    onSuccess: () => change(false),
  })
  const change = (o: boolean) => {
    onOpenChange(o)
    if (o) return
    setId(noIdentity)
    go.reset()
  }
  return (
    <ConfirmDialog open={open} onOpenChange={change} title={title} description={description} confirmLabel={label} loading={go.isPending} disabled={!id.password} onConfirm={() => go.mutate()}>
      <Identity value={id} onChange={setId} />
      {go.error && <ErrorState message={errorMessage(go.error)} />}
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
      <DialogContent size="lg" title="Upgrade from a Terminal" description="It does the same as the button, with the backup first.">
        <Commands {...commands} />
      </DialogContent>
    </DialogRoot>
  )
}

export function LastUpgradeDialog({ u, open, onOpenChange }: Open & { u: UpgradeInfo }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title="Last Upgrade" description={lastUpgrade(u)}>
        {u.status?.log.trim() && <Log text={u.status.log} />}
      </DialogContent>
    </DialogRoot>
  )
}

/** When Servera may update itself (ADR 0104). */
export function AutoUpdateDialog({ v, u, open, onOpenChange }: Open & { v: VersionInfo; u: UpgradeInfo }) {
  const [major, minor] = series(v.current).split('.')
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Update Automatically" description={`Servera installs ${major}.${minor}.x by itself, with a backup first. ${major}.${Number(minor) + 1} waits for you.`}>
        <AutoUpdateForm u={u} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function AutoUpdateForm({ u, onDone }: { u: UpgradeInfo; onDone: () => void }) {
  const qc = useQueryClient()
  const on = !!u.auto
  const [w, setW] = useState(u.auto?.window ?? DEFAULT_WINDOW)
  const [id, setId] = useState(noIdentity)
  const save = useMutation({
    mutationFn: async (window: typeof w | undefined) => {
      await (window ? api.setAutoUpgrade(window, id.password, id.code) : api.setAutoUpgrade())
      await qc.refetchQueries({ queryKey: keys.upgrade })
    },
    meta: { silent: true }, // shown in the form
    onSuccess: onDone,
  })
  const turningOff = save.isPending && !save.variables
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(w)
      }}
    >
      <UpdateWindowFields value={w} onChange={setW} />
      <Identity value={id} onChange={setId} />
      {save.error && <ErrorState message={errorMessage(save.error)} />}
      <DialogFooter
        aside={
          on && (
            <Button variant="ghost" className="-ml-4" loading={turningOff} disabled={save.isPending} onClick={() => save.mutate(undefined)}>
              Turn Off
            </Button>
          )
        }
      >
        <Button onClick={onDone}>Cancel</Button>
        <Button type="submit" variant="primary" loading={save.isPending && !turningOff} disabled={!id.password || save.isPending}>
          {on ? 'Save' : 'Turn On'}
        </Button>
      </DialogFooter>
    </form>
  )
}

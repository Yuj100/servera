import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { GitHubAccountChecklist } from '@/components/GitHubAccounts'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { githubAccounts, type GitHubAccount } from '@/lib/githubAccounts'
import { gitConnectionsQuery, githubQuery, keys } from '@/lib/queries'
import { setCurrentWorkspace } from '@/lib/workspace'

export function NewWorkspaceDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { accounts, known } = useAccounts(open)
  return (
    <DialogRoot open={open && known} onOpenChange={onOpenChange}>
      <DialogContent title="New Workspace">
        <NewWorkspace accounts={accounts} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

/**
 * The installation's git accounts, read before the dialog comes so that it does not grow under the eyes.
 * When no answer comes soon, it does not wait for one.
 */
function useAccounts(asked: boolean) {
  const github = useQuery({ ...githubQuery, staleTime: 30_000, enabled: asked })
  const connections = useQuery({ ...gitConnectionsQuery, staleTime: 30_000, enabled: asked })
  const [late, setLate] = useState(false)
  useEffect(() => {
    if (!asked) return
    const timer = setTimeout(() => setLate(true), 500)
    return () => {
      clearTimeout(timer)
      setLate(false)
    }
  }, [asked])
  return { accounts: githubAccounts(github.data, connections.data), known: late || !(github.isLoading || connections.isLoading) }
}

/** The same accounts for Create, which waits for those still on their way: with none, the workspace could deploy from nowhere. */
async function readAccounts(qc: QueryClient) {
  const [github, connections] = await Promise.all([
    qc.ensureQueryData(githubQuery).catch(() => undefined),
    qc.ensureQueryData(gitConnectionsQuery).catch(() => undefined),
  ])
  return githubAccounts(github, connections)
}

/** A name, and the git accounts it may use (ADR 0042): all of them, unless one is unticked. */
function NewWorkspace({ accounts, onDone }: { accounts: GitHubAccount[]; onDone: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [off, setOff] = useState<string[]>([])
  const create = useMutation({
    mutationFn: async () => {
      const all = await readAccounts(qc)
      return api.createWorkspace(name.trim(), all.map((a) => a.id).filter((a) => !off.includes(a)))
    },
    onSuccess: async (ws) => {
      await qc.invalidateQueries({ queryKey: keys.me })
      setCurrentWorkspace(ws.id)
      onDone()
      toast.success(`${ws.name} created`)
      void navigate({ to: '/' })
    },
  })
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (name.trim()) create.mutate()
      }}
      className="flex flex-col gap-5"
    >
      <Field label="Name" htmlFor="workspace-name">
        <Input id="workspace-name" autoFocus autoComplete="off" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} />
      </Field>
      {accounts.length > 0 && (
        <div className="flex flex-col gap-2">
          <p className="text-body font-medium">Can deploy from</p>
          <GitHubAccountChecklist
            accounts={accounts}
            isOn={(id) => !off.includes(id)}
            onToggle={(id) => setOff(off.includes(id) ? off.filter((x) => x !== id) : [...off, id])}
          />
        </div>
      )}
      <DialogFooter>
        <Button onClick={onDone}>Cancel</Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create
        </Button>
      </DialogFooter>
    </form>
  )
}

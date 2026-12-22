import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { toast } from 'sonner'
import { GitHubAccountChecklist } from '@/components/GitHubAccounts'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { githubAccounts } from '@/lib/githubAccounts'
import { gitConnectionsQuery, githubQuery, keys } from '@/lib/queries'
import { setCurrentWorkspace } from '@/lib/workspace'

export function NewWorkspaceDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      {open && (
        <DialogContent title="New Workspace">
          <NewWorkspace onDone={() => onOpenChange(false)} />
        </DialogContent>
      )}
    </DialogRoot>
  )
}

/** A name, and the installation's git accounts it may use (ADR 0042): all of them, unless one is unticked. */
function NewWorkspace({ onDone }: { onDone: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const github = useQuery({ ...githubQuery, staleTime: 30_000 })
  const connections = useQuery({ ...gitConnectionsQuery, staleTime: 30_000 })
  const accounts = githubAccounts(github.data, connections.data)
  const [name, setName] = useState('')
  const [off, setOff] = useState<string[]>([])
  const create = useMutation({
    mutationFn: () => api.createWorkspace(name.trim(), accounts.map((a) => a.id).filter((a) => !off.includes(a))),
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
        <Button variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create
        </Button>
      </DialogFooter>
    </form>
  )
}

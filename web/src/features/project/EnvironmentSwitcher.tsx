import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Environment } from '@/lib/types'

export function NewEnvironmentDialog({
  open,
  onOpenChange,
  ...form
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  projectId: string
  environments: Environment[]
  defaultFrom: string
  onCreated: (id: string) => void
}) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="New Environment">
        {/* Mounted only while open, so its state starts fresh every time. */}
        <NewEnvironmentForm {...form} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function NewEnvironmentForm({
  projectId,
  environments,
  defaultFrom,
  onCreated,
  onDone,
}: {
  projectId: string
  environments: Environment[]
  defaultFrom: string
  onCreated: (id: string) => void
  onDone: () => void
}) {
  const [name, setName] = useState('')
  const [from, setFrom] = useState(defaultFrom)
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api.createEnvironment(projectId, { name: name.trim(), from: from || undefined }),
    onSuccess: (env) => {
      void qc.invalidateQueries({ queryKey: keys.project(projectId) })
      onDone()
      onCreated(env.id)
    },
  })
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate()
      }}
    >
      <Field label="Name" htmlFor="env-name">
        <Input id="env-name" autoFocus required placeholder="staging" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field
        label="Copy from"
        htmlFor="env-from"
        hint={
          from
            ? 'Settings and variables. Volumes start empty, and domains stay where they are.'
            : 'The services are there, without their settings.'
        }
      >
        <Select id="env-from" value={from} onChange={(e) => setFrom(e.target.value)}>
          <option value="">Empty environment</option>
          {environments.map((e) => (
            <option key={e.id} value={e.id}>
              {e.name}
            </option>
          ))}
        </Select>
      </Field>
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

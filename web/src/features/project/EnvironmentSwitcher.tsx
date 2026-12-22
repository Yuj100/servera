import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { Field, Input, Select } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Environment } from '@/lib/types'
import { Problems } from './Problems'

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
    meta: { silent: true },
    onSuccess: async (env) => {
      // Its page asks the project whether it is there.
      await qc.invalidateQueries({ queryKey: keys.project(projectId) })
      onDone()
      onCreated(env.id)
    },
  })
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => create.mutate()}
    >
      <Field label="Name" htmlFor="env-name" wants={!name.trim() && 'Enter a name'}>
        <Input id="env-name" autoFocus placeholder="staging" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field
        label="Copy from"
        htmlFor="env-from"
        hint={from ? 'Its services and variables, without data, domains and sealed values' : 'The same services, each still to be set up'}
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
      {create.isError && <Problems says={[errorMessage(create.error)]} />}
      <DialogFooter>
        <DialogCancel onClick={onDone} />
        <Button type="submit" variant="primary" loading={create.isPending}>
          Create
        </Button>
      </DialogFooter>
    </Form>
  )
}

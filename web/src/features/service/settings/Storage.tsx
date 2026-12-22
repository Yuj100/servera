import { useMutation, useQueryClient } from '@tanstack/react-query'
import { HardDrive } from 'lucide-react'
import { useState } from 'react'
import { EmptyRow, Group } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Volume } from '@/lib/types'
import { checkMountPath } from './checks'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { tellPill, useSettings } from './useSettings'

/** The volume a service keeps its files on. How full it is, its server and its removal are on its own page. */
export function Storage() {
  const { ctx, config, canEdit } = useSettings()
  const { volumes } = ctx.node
  const [adding, setAdding] = useState(false)
  const replicas = config.deploy.replicas || 1
  return (
    <Group>
      {volumes.map((v) => (
        <VolumeRow key={v.id} v={v} />
      ))}
      {volumes.length === 0 && (
        <EmptyRow
          action={
            canEdit && (
              <Button variant="primary" size="sm" onClick={() => setAdding(true)}>
                Add Volume
              </Button>
            )
          }
        >
          Files it writes are lost with each deployment
        </EmptyRow>
      )}
      <DialogRoot open={adding} onOpenChange={setAdding}>
        <DialogContent
          title="Add Volume"
          description={`A folder that outlives deployments.${replicas > 1 ? ` The service then runs as 1 replica, not ${replicas}.` : ''}`}
        >
          <VolumeForm onDone={() => setAdding(false)} />
        </DialogContent>
      </DialogRoot>
    </Group>
  )
}

export function VolumeRow({ v, id = v.id }: { v: Volume; id?: string }) {
  const { deployment } = useSettings().ctx.node
  return (
    <SettingRow
      id={id}
      lead={<HardDrive className="size-5 text-fg-muted" />}
      title={<span className="font-mono text-caption">{v.mountPath}</span>}
      // The server it is on is known once something was deployed with it.
      waiting={deployment && !v.nodeId ? 'Not deployed yet' : undefined}
      value={v.usedBytes > 0 ? `${bytes(v.usedBytes)} used` : undefined}
      to={{ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, volume: v.id, service: undefined, tab: undefined, section: undefined, target: undefined }) }}
    />
  )
}

function VolumeForm({ onDone }: { onDone: () => void }) {
  const { ctx, config } = useSettings()
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const [path, setPath] = useState('')
  const [left, setLeft] = useState(false)
  const wrong = checkMountPath(path.trim())
  const add = useMutation({
    mutationFn: () => api.createVolume(service.id, env, path.trim()),
    meta: { silent: true },
    onSuccess: async () => {
      tellPill(ctx, config)
      await qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, env) })
    },
  })
  return (
    <DialogForm submit="Add" disabled={!path.trim() || !!wrong} onDone={onDone} onSubmit={() => add.mutateAsync()}>
      <Field label="Mount path" htmlFor="volume-path" error={left && path ? wrong : undefined}>
        <Input
          id="volume-path"
          className="font-mono"
          placeholder="/data"
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="none"
          value={path}
          aria-invalid={(left && !!path && !!wrong) || undefined}
          onChange={(e) => {
            setPath(e.target.value)
            setLeft(false)
          }}
          onBlur={() => setLeft(true)}
        />
      </Field>
    </DialogForm>
  )
}

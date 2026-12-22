import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Volume } from '@/lib/types'
import { checkMountPath } from './checks'
import { DialogForm, TextField } from './DialogForm'
import { SettingRow } from './fields'
import { tellPill, useSettings } from './useSettings'

/** The volume an app keeps its files on, or the way to one. How full it is, its server and its removal are on its own page. */
export function VolumeRows() {
  const { ctx, config, canEdit } = useSettings()
  const { volumes } = ctx.node
  const [adding, setAdding] = useState(false)
  const replicas = config.deploy.replicas || 1
  return (
    <>
      {volumes.map((v, i) => (
        <VolumeRow key={v.id} v={v} id={i ? v.id : undefined} />
      ))}
      {volumes.length === 0 && (
        <SettingRow id="volume" title="Volume" hint="A folder that outlives deployments. Files written anywhere else are lost with each." value={canEdit ? undefined : 'None'}>
          {canEdit && (
            <Button size="sm" onClick={() => setAdding(true)}>
              Add…
            </Button>
          )}
        </SettingRow>
      )}
      <DialogRoot open={adding} onOpenChange={setAdding}>
        <DialogContent
          title="Add Volume"
          description={`A folder that outlives deployments.${replicas > 1 ? ` The service then runs as 1 replica, not ${replicas}.` : ''}`}
        >
          <VolumeForm onDone={() => setAdding(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

export function VolumeRow({ v, id = 'volume' }: { v: Volume; id?: string }) {
  const { deployment } = useSettings().ctx.node
  return (
    <SettingRow
      id={id}
      title="Volume"
      // The server it is on is known once something was deployed with it.
      waiting={deployment && !v.nodeId ? 'Not deployed yet' : undefined}
      value={
        <>
          <span className="font-mono text-caption">{v.mountPath}</span>
          {v.usedBytes > 0 && ` · ${bytes(v.usedBytes)}`}
        </>
      }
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
  const add = useMutation({
    mutationFn: () => api.createVolume(service.id, env, path.trim()),
    meta: { silent: true },
    onSuccess: async () => {
      tellPill(ctx, config)
      await qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, env) })
    },
  })
  return (
    <DialogForm submit="Add" disabled={!path.trim()} wrong={!!checkMountPath(path.trim())} onDone={onDone} onSubmit={() => add.mutateAsync()}>
      <TextField label="Mount path" mono placeholder="/data" value={path} onChange={setPath} check={checkMountPath} />
    </DialogForm>
  )
}

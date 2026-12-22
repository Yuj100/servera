import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Select } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { bytes, dayTime } from '@/lib/format'
import { canvasQuery, useBackups } from '@/lib/queries'
import type { Environment, PreviewDatabase, ProjectPreviews, UUID } from '@/lib/types'
import { limitChoices, sleepChoices } from './previews'
import { useSetPreviews } from './usePreviews'

/** What a preview is made from, and how long it stays awake; saved together, since a backup belongs to its environment. */
export function PreviewSettingsDialog({ projectId, bases, previews, open, onClose }: { projectId: UUID; bases: Environment[]; previews: ProjectPreviews; open: boolean; onClose: () => void }) {
  const { settings, base: saved } = previews
  const [base, setBase] = useState(saved?.id ?? '')
  const [sleep, setSleep] = useState(settings.sleepMinutes === 30 ? 0 : (settings.sleepMinutes ?? 0))
  const [limit, setLimit] = useState(settings.limit ?? 5)
  /** The backup each database starts from; none, and it starts empty (ADR 0087). */
  const [seeds, setSeeds] = useState<Record<UUID, UUID>>(() => Object.fromEntries((settings.seeds ?? []).map((s) => [s.serviceId, s.backupId])))
  const databases = useDatabases(projectId, base, previews, open)
  // The dialog shows a failure itself.
  const save = useSetPreviews(projectId, { silent: true })
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Each Preview">
        <form
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            const chosen = databases.flatMap((d) => (seeds[d.id] ? [{ serviceId: d.id, backupId: seeds[d.id] }] : []))
            save.mutate({ enabled: settings.enabled, baseEnvironmentId: base, limit, sleepMinutes: sleep, seeds: chosen }, { onSuccess: onClose })
          }}
        >
          {bases.length > 1 && (
            <Field label="Copied from" htmlFor="preview-base">
              <Select
                id="preview-base"
                value={base}
                onChange={(e) => {
                  setBase(e.target.value)
                  // A backup is of one environment's database.
                  setSeeds({})
                }}
              >
                {bases.map((e) => (
                  <option key={e.id} value={e.id}>
                    {e.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          {databases.map((d) => (
            <DataField key={`${base}:${d.id}`} database={d} environmentId={base} value={seeds[d.id] ?? ''} onChange={(b) => setSeeds((s) => ({ ...s, [d.id]: b }))} />
          ))}
          {databases.some((d) => seeds[d.id]) && (
            <p className="-mt-3 text-caption text-fg-subtle">The code of every pull request can read this data, except those from forks.</p>
          )}
          <div className="grid grid-cols-2 gap-3">
            <Field label="Sleep after" htmlFor="preview-sleep">
              <Select id="preview-sleep" value={sleep} onChange={(e) => setSleep(Number(e.target.value))}>
                {sleepChoices(sleep).map(([minutes, label]) => (
                  <option key={minutes} value={minutes}>
                    {label}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="At most" htmlFor="preview-limit">
              <Select id="preview-limit" value={limit} onChange={(e) => setLimit(Number(e.target.value))}>
                {limitChoices(limit).map((n) => (
                  <option key={n} value={n}>
                    {n} at once
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          {save.error && <ErrorState message={errorMessage(save.error)} />}
          <DialogFooter>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" loading={save.isPending}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

/** The databases of an environment that a preview could start with data. */
function useDatabases(projectId: UUID, environmentId: UUID, previews: ProjectPreviews, open: boolean): PreviewDatabase[] {
  const isSaved = environmentId === previews.base?.id
  const canvas = useQuery({ ...canvasQuery(projectId, environmentId), enabled: open && !isSaved && !!environmentId })
  if (isSaved) return previews.databases
  return (canvas.data?.services ?? []).flatMap(({ service: s }) =>
    // The server knows how to restore every engine but Redis.
    s.database && s.database.engine !== 'redis' && !s.standbyOf ? [{ id: s.id, name: s.name, engine: s.database.engine }] : [],
  )
}

function DataField({ database, environmentId, value, onChange }: { database: PreviewDatabase; environmentId: UUID; value: UUID; onChange: (backupId: UUID) => void }) {
  const backups = useBackups(database.id, environmentId)
  const usable = (backups.data ?? []).filter((b) => b.kind === 'logical' && b.status === 'succeeded')
  const id = `preview-data-${database.id}`
  const { seed } = database
  return (
    <Field label={`Data in ${database.name}`} htmlFor={id}>
      <Select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{backups.data && usable.length === 0 ? 'None, it has no backup yet' : 'None'}</option>
        {/* The chosen one stays a choice while the list is on its way, and when it is gone. */}
        {value && !usable.some((b) => b.id === value) && <option value={value}>{!seed || seed.missing ? 'A backup that is gone' : `${dayTime(seed.createdAt)} · ${bytes(seed.sizeBytes)}`}</option>}
        {usable.map((b) => (
          <option key={b.id} value={b.id}>
            {dayTime(b.createdAt)} · {bytes(b.sizeBytes)}
          </option>
        ))}
      </Select>
    </Field>
  )
}

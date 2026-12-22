import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { LinkProps } from '@tanstack/react-router'
import { Pause, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ActionRow, EmptyRow, Group } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Select } from '@/components/ui/Input'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { megabytes, percent, relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, useIsAdmin } from '@/lib/queries'
import type { Monitor, MonitorList } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { alertSpan, alertText, givenName, isWindowed, METRICS, metricText } from './alertWords'
import { checkAmount, wholeNumber } from './checks'
import { DialogForm, NumberField } from './DialogForm'
import { FailedRow, SettingRow } from './fields'
import { useSettings } from './useSettings'

/** What someone wants to be told about this service: a number, and when it is too much. */
export function Alerts() {
  const { ctx, canEdit } = useSettings()
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const key = keys.monitors(service.id, env)
  const monitors = useQuery({ queryKey: key, queryFn: () => api.monitors(service.id, env), refetchInterval: 60_000 })
  const { data } = monitors
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<Monitor>()
  const [fresh, markFresh] = useFresh(2400)
  const put = (change: (list: Monitor[]) => Monitor[]) => {
    qc.setQueryData<MonitorList>(key, (d) => d && { ...d, monitors: change(d.monitors) })
    void qc.invalidateQueries({ queryKey: key })
  }
  const pause = useMutation({
    mutationFn: (m: Monitor) => api.updateMonitor(m.id, { enabled: !m.enabled }),
    onSuccess: (saved) => put((list) => list.map((m) => (m.id === saved.id ? saved : m))),
  })
  const putBack = useMutation({
    mutationFn: ({ metric, comparison, threshold, durationMinutes, enabled, ...m }: Monitor) =>
      api.createMonitor(service.id, env, { name: givenName({ metric, comparison, threshold, ...m }), metric, comparison, threshold, durationMinutes, enabled }),
    onSuccess: (m) => {
      markFresh(m.id)
      put((list) => [...list, m])
    },
  })
  const remove = useMutation({
    mutationFn: (m: Monitor) => api.deleteMonitor(m.id),
    onSuccess: (_, m) => {
      withViewTransition(() => put((list) => list.filter((x) => x.id !== m.id)))
      toast('Alert deleted', { duration: 10_000, action: { label: 'Put Back', onClick: () => putBack.mutate(m) } })
    },
  })
  if (monitors.isLoadingError)
    return (
      <Group>
        <FailedRow title="Alerts" query={monitors} />
      </Group>
    )
  if (!data) return <SkeletonRows rows={1} />

  const edit = (m?: Monitor) => {
    setEditing(m)
    setOpen(true)
  }
  return (
    <Group>
      {/* A server that does not know yet says nothing. */}
      {data.monitors.length > 0 && data.heard === false && <NobodyHears />}
      {data.monitors.map((m) => {
        const alerting = m.enabled && m.state === 'alerting'
        const name = givenName(m)
        const watches = alertText(m)
        return (
          <div key={m.id} style={{ viewTransitionName: `alert-${m.id}` }} className={cn(fresh === m.id && 'animate-row-fresh')}>
            <SettingRow
              id={m.id}
              // On a phone a long one takes a second line.
              title={name ? <span className="line-clamp-2 whitespace-normal">{name}</span> : watches}
              note={
                [name && watches, alerting && m.lastValue !== null && `${metricText(m.metric, m.lastValue)} now`, alerting && m.stateChangedAt && `began ${relativeTime(m.stateChangedAt)}`]
                  .filter(Boolean)
                  .join(' · ') || undefined
              }
              tone={alerting ? 'danger' : undefined}
              value={m.enabled ? alertSpan(m) : 'Paused'}
              menuLabel={`More for ${name ?? watches}`}
              menu={
                canEdit && (
                  <>
                    <MenuItem icon={<Pencil />} onSelect={() => edit(m)}>
                      Edit…
                    </MenuItem>
                    <MenuItem icon={m.enabled ? <Pause /> : <Play />} onSelect={() => pause.mutate(m)}>
                      {m.enabled ? 'Pause' : 'Resume'}
                    </MenuItem>
                    <MenuSeparator />
                    <MenuItem danger icon={<Trash2 />} onSelect={() => remove.mutate(m)}>
                      Delete
                    </MenuItem>
                  </>
                )
              }
            />
          </div>
        )
      })}
      {data.monitors.length === 0 ? (
        <EmptyRow
          action={
            canEdit && (
              <Button variant="primary" size="sm" onClick={() => edit()}>
                Add Alert
              </Button>
            )
          }
        >
          No alerts yet
        </EmptyRow>
      ) : (
        canEdit && (
          <ActionRow icon={<Plus />} onPress={() => edit()}>
            Add Alert
          </ActionRow>
        )
      )}
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title={editing ? 'Edit Alert' : 'Add Alert'}>
          <AlertForm
            alert={editing}
            list={data}
            onSaved={(m) => {
              markFresh(m.id)
              put((list) => (editing ? list.map((x) => (x.id === m.id ? m : x)) : [...list, m]))
            }}
            onDone={() => setOpen(false)}
          />
        </DialogContent>
      </DialogRoot>
    </Group>
  )
}

/** An alert that reaches no one looks like one that has nothing to say. Who can change that does it from here. */
function NobodyHears() {
  const { ctx } = useSettings()
  const admin = useIsAdmin()
  const project = useIsProjectAdmin(ctx.projectId)
  const channel = admin
    ? { value: 'Add Channel', to: { to: '/settings/$pane', params: { pane: 'notifications' } } as LinkProps }
    : project && { value: 'Add Webhook', to: { to: '/projects/$projectId/settings/$pane', params: { projectId: ctx.projectId, pane: 'webhooks' } } as LinkProps }
  return <SettingRow id="heard" title="These reach no one yet" {...channel} />
}

const checkMinutes = wholeNumber(1, 1440)

function AlertForm({ alert, list, onSaved, onDone }: { alert: Monitor | undefined; list: MonitorList; onSaved: (m: Monitor) => void; onDone: () => void }) {
  const { ctx } = useSettings()
  const { service, deployment, cpuPercent, memoryMB } = ctx.node
  // A database answers no HTTP requests to count.
  const offered = Object.keys(METRICS).filter((m) => m in list.metrics && (m === alert?.metric || service.kind !== 'database' || !m.startsWith('http_')))
  const [metric, setMetric] = useState(alert?.metric ?? offered[0])
  const [comparison, setComparison] = useState(alert?.comparison ?? 'above')
  const [threshold, setThreshold] = useState(alert ? String(alert.threshold) : METRICS[metric].usual.threshold)
  const [minutes, setMinutes] = useState(String(alert?.durationMinutes ?? 5))
  const known = METRICS[metric]
  const check = checkAmount(known?.most)
  const measured = list.monitors.find((m) => m.metric === metric && m.enabled)?.lastValue
  const now =
    deployment?.status !== 'active'
      ? undefined
      : metric === 'cpu_percent'
        ? percent(cpuPercent)
        : metric === 'memory_mb'
          ? megabytes(memoryMB)
          : measured != null
            ? metricText(metric, measured)
            : undefined
  return (
    <DialogForm
      submit={alert ? 'Save' : 'Add'}
      disabled={!threshold}
      wrong={!!check(threshold) || !!checkMinutes(minutes)}
      onDone={onDone}
      onSubmit={async () => {
        const input = { metric, comparison, threshold: Number(threshold), durationMinutes: Number(minutes || 5) }
        onSaved(await (alert ? api.updateMonitor(alert.id, input) : api.createMonitor(service.id, ctx.environment.id, input)))
      }}
    >
      <Field label="Watch" htmlFor="alert-metric" hint={known?.hint}>
        <Select
          id="alert-metric"
          value={metric}
          onChange={(e) => {
            const { usual } = METRICS[e.target.value]
            setMetric(e.target.value)
            // Another number has another scale.
            setThreshold(usual.threshold)
            setComparison(usual.comparison ?? 'above')
          }}
        >
          {(offered.includes(metric) ? offered : [metric, ...offered]).map((m) => (
            <option key={m} value={m}>
              {METRICS[m]?.label ?? m}
            </option>
          ))}
        </Select>
      </Field>
      {/* Three beside each other have no room for a number on the narrowest phones. */}
      <div className="grid grid-cols-2 items-start gap-3 min-[360px]:grid-cols-3">
        <Field label="Is" htmlFor="alert-comparison" className="max-[359px]:col-span-2">
          <Select id="alert-comparison" value={comparison} onChange={(e) => setComparison(e.target.value as Monitor['comparison'])}>
            <option value="above">Above</option>
            <option value="below">Below</option>
          </Select>
        </Field>
        <NumberField label="Threshold" kind="decimal" value={threshold} onChange={setThreshold} check={check} unit={known?.unit} hint={now && `Now ${now}`} />
        <NumberField label={isWindowed(metric) ? 'Within' : 'For'} value={minutes} onChange={setMinutes} check={checkMinutes} unit="min" placeholder="5" />
      </div>
    </DialogForm>
  )
}

import { useQuery } from '@tanstack/react-query'
import { Command } from 'cmdk'
import { Check } from 'lucide-react'
import { useId, useState } from 'react'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { ActionRow, Group, Groups } from '@/components/Pane'
import { ServiceIcon } from '@/components/ServiceIcon'
import { FieldButton } from '@/components/ui/FieldButton'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { searchRow } from '@/components/ui/SearchField'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { paletteFilter } from '@/lib/paletteFilter'
import { stackMarksQuery, useUpdateService } from '@/lib/queries'
import { useIsProjectAdmin } from '@/lib/workspace'
import { Anchor, Column, FieldRow, SettingRow } from './fields'
import { useSettings } from './useSettings'

/** What an app is called and how it looks, and its end. */
export function General({ onDeleted }: { onDeleted: () => void }) {
  return (
    <Groups>
      <Group>
        <NameRow />
        <IconRow />
      </Group>
      <DeleteGroup onDeleted={onDeleted} />
    </Groups>
  )
}

export function NameRow() {
  const { ctx } = useSettings()
  const { service } = ctx.node
  const rename = useUpdateService(ctx.projectId, { silent: true })
  return (
    <FieldRow
      id="name"
      title="Name"
      value={service.name}
      maxLength={64}
      check={(name) => (name ? undefined : 'It needs a name.')}
      onSave={(name) => rename.mutateAsync({ id: service.id, name })}
    />
  )
}

export function DeleteGroup({ onDeleted }: { onDeleted: () => void }) {
  const { ctx } = useSettings()
  const admin = useIsProjectAdmin(ctx.projectId)
  const [deleting, setDeleting] = useState(false)
  if (!admin) return null
  return (
    <Group>
      <Anchor id="delete">
        <ActionRow danger onPress={() => setDeleting(true)}>
          Delete Service…
        </ActionRow>
      </Anchor>
      <DeleteServiceDialog service={ctx.node.service} projectId={ctx.projectId} open={deleting} onOpenChange={setDeleting} onDeleted={onDeleted} />
    </Group>
  )
}

/** The logos of the known images (ServiceIcon draws them); every template brings its own. */
const LOGOS = [
  { icon: 'postgres', name: 'PostgreSQL' },
  { icon: 'mysql', name: 'MySQL' },
  { icon: 'mariadb', name: 'MariaDB' },
  { icon: 'mongo', name: 'MongoDB' },
  { icon: 'redis', name: 'Redis' },
]

/** The logo a service shows: that of what it runs, unless another is chosen. */
function IconRow() {
  const { ctx, canEdit } = useSettings()
  const { service, config } = ctx.node
  const { data: stacks } = useQuery(stackMarksQuery)
  const update = useUpdateService(ctx.projectId, { silent: true })
  const field = useId()
  const [open, setOpen] = useState(false)
  const all = [...LOGOS, ...(stacks ?? []).map((s) => ({ icon: s.icon, name: s.name }))].sort((a, b) => a.name.localeCompare(b.name))
  const now = all.find((l) => l.icon === service.icon)
  const name = now?.name ?? 'Automatic'
  const mark = <ServiceIcon service={service} source={config.source} size="xs" />
  if (!canEdit) return <SettingRow id="icon" title="Icon" value={<span className="flex items-center gap-2">{mark}{name}</span>} />
  const pick = (icon: string) => {
    setOpen(false)
    if (icon !== (now?.icon ?? '')) update.mutate({ id: service.id, icon })
  }
  const item = (icon: string, label: string) => (
    <Command.Item key={icon} value={label} onSelect={() => pick(icon)} className="flex h-9 cursor-default items-center gap-3 rounded-control px-2.5 text-body outline-none select-none data-[selected=true]:bg-surface-2">
      <ServiceIcon service={icon ? { template: '', kind: 'app', icon } : { ...service, icon: '' }} source={icon ? undefined : config.source} size="xs" />
      <span className="min-w-0 flex-1 truncate">{label}</span>
      <Check className={cn('size-4 shrink-0', icon !== (now?.icon ?? '') && 'invisible')} aria-hidden />
    </Command.Item>
  )
  return (
    <SettingRow id="icon" title="Icon" htmlFor={field} problem={update.error ? errorMessage(update.error) : undefined} wide>
      <Column>
        <PopoverRoot open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <FieldButton id={field} aria-label={`Icon: ${name}`} icon={mark}>
              {name}
            </FieldButton>
          </PopoverTrigger>
          <PopoverContent className="flex w-(--radix-popover-trigger-width) flex-col">
            <Command filter={paletteFilter} label="Icons" loop className="flex min-h-0 flex-col">
              <Command.Input autoFocus placeholder="Search" className={searchRow} />
              <Command.List className="max-h-80 min-h-0 overflow-y-auto p-1.5">
                <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">No icon matches</Command.Empty>
                {item('', 'Automatic')}
                {all.map((l) => item(l.icon, l.name))}
              </Command.List>
            </Command>
          </PopoverContent>
        </PopoverRoot>
      </Column>
    </SettingRow>
  )
}

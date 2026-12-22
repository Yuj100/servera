import { useNavigate, useRouterState } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { ArrowDownToLine, Check, ExternalLink, GitPullRequest, HardDrive, Plus } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ProjectLogo } from '@/components/ProjectLogo'
import { ServiceIcon } from '@/components/ServiceIcon'
import { StatusDot } from '@/components/ui/Badge'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { NewEnvironmentDialog } from '@/features/project/EnvironmentSwitcher'
import { SyncEnvironmentDialog } from '@/features/project/SyncEnvironmentDialog'
import { cn } from '@/lib/cn'
import { paletteFilter } from '@/lib/paletteFilter'
import { useProjects } from '@/lib/queries'
import { serviceWord } from '@/lib/status'
import type { CanvasService, Environment, Volume } from '@/lib/types'
import { PathChevron } from './Bar'
import { pathMenu, pathName } from './barStyles'

/** What else is here, behind a name in the path. Typing finds one; a field to type in shows only for a long list. */
function Picker({
  trigger,
  label,
  placeholder,
  long,
  children,
  footer,
  open,
  onOpenChange,
}: {
  trigger: ReactNode
  label: string
  placeholder: string
  long: boolean
  children: ReactNode
  footer?: ReactNode
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  return (
    <PopoverRoot open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger aria-label={label} className={pathMenu}>
        {trigger}
        <PathChevron />
      </PopoverTrigger>
      <PopoverContent className="w-72">
        <Command filter={paletteFilter} loop>
          <Command.Input
            autoFocus={long || window.matchMedia('(pointer: fine)').matches}
            placeholder={placeholder}
            className={long ? 'h-12 w-full bg-transparent px-4 text-lead outline-none placeholder:text-fg-subtle' : 'sr-only'}
          />
          <Command.List className={cn('max-h-80 overflow-y-auto p-1.5', long && 'pt-0')}>
            <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">Nothing found</Command.Empty>
            {children}
          </Command.List>
          {footer && <div className="border-t border-border p-1.5">{footer}</div>}
        </Command>
      </PopoverContent>
    </PopoverRoot>
  )
}

/** Fewer than this are seen at a glance. */
const LONG = 8

const groupClass =
  '[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-1.5 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-fg-subtle'

const itemClass =
  'flex h-10 cursor-default items-center gap-2.5 rounded-control px-2.5 text-body outline-none select-none data-[selected=true]:bg-surface-3'

export function ProjectPicker({ projectId, name }: { projectId: string; name: string }) {
  const [open, setOpen] = useState(false)
  const navigate = useNavigate()
  const projects = useProjects()
  const current = projects.data?.find((p) => p.id === projectId)
  return (
    <Picker
      open={open}
      onOpenChange={setOpen}
      label={`Project: ${name}. Switch project`}
      placeholder="Find a project"
      long={(projects.data?.length ?? 0) > LONG}
      trigger={
        <>
          <ProjectLogo logo={current?.logo} size="sm" />
          <span className="min-w-0 truncate">{name}</span>
        </>
      }
      footer={
        <Command.Item
          value="__new"
          onSelect={() => {
            setOpen(false)
            void navigate({ to: '/new' })
          }}
          className={itemClass}
        >
          <Plus className="size-4 text-fg-muted" />
          New Project
        </Command.Item>
      }
    >
      {projects.data?.map((p) => (
        <Command.Item
          key={p.id}
          value={`${p.name} ${p.id}`}
          onSelect={() => {
            setOpen(false)
            void navigate({ to: '/projects/$projectId', params: { projectId: p.id }, search: {} })
          }}
          className={itemClass}
        >
          <ProjectLogo logo={p.logo} size="sm" />
          <span className="min-w-0 flex-1 truncate">{p.name}</span>
          {p.id === projectId && <Check className="size-4 shrink-0 text-fg-muted" aria-label="Current project" />}
        </Command.Item>
      ))}
    </Picker>
  )
}

/** The service that is open, and the others beside it, in the order of their names. */
export function ServicePicker({
  projectId,
  env,
  services,
  current,
  volume,
}: {
  projectId: string
  env: string | undefined
  services: CanvasService[]
  current: CanvasService
  volume?: Volume
}) {
  const [open, setOpen] = useState(false)
  const navigate = useNavigate()
  const name = volume?.name ?? current.service.name
  const label = (
    <>
      {volume ? <HardDrive className="size-4 shrink-0 text-fg-muted" /> : <ServiceIcon service={current.service} source={current.config.source} size="xs" />}
      <span className="min-w-0 truncate">{name}</span>
    </>
  )
  if (services.length < 2) return <span className={pathName}>{label}</span>
  return (
    <Picker open={open} onOpenChange={setOpen} label={`${name}. Switch service`} placeholder="Find a service" long={services.length > LONG} trigger={label}>
      {[...services]
        .sort((a, b) => a.service.name.localeCompare(b.service.name))
        .map((s) => (
          <Command.Item
            key={s.service.id}
            value={`${s.service.name} ${s.service.id}`}
            onSelect={() => {
              setOpen(false)
              void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env, service: s.service.id } })
            }}
            className={itemClass}
          >
            <ServiceIcon service={s.service} source={s.config.source} size="xs" />
            <span className="min-w-0 flex-1 truncate">{s.service.name}</span>
            <StatusDot info={serviceWord(s.state)} />
          </Command.Item>
        ))}
    </Picker>
  )
}

export function EnvironmentPicker({
  projectId,
  environments,
  current,
}: {
  projectId: string
  environments: Environment[]
  current: Environment
}) {
  const [open, setOpen] = useState(false)
  const [creating, setCreating] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const navigate = useNavigate()
  const location = useRouterState({ select: (s) => s.location })
  // Switching keeps the place (canvas, logs, settings…) and changes only the environment.
  const go = (envId: string) =>
    void navigate({
      to: location.pathname,
      search: { env: envId },
    } as never)
  return (
    <>
      <Picker
        open={open}
        onOpenChange={setOpen}
        label={`Environment: ${current.name}. Switch environment`}
        placeholder="Find an environment"
        long={environments.length > LONG}
        trigger={
          current.preview ? (
            <span className="flex min-w-0 items-center gap-1.5 sm:max-w-56">
              <GitPullRequest className="size-4 shrink-0 text-fg-muted" aria-hidden />
              <span className="truncate">#{current.preview.number} {current.preview.title}</span>
            </span>
          ) : (
            <span className="min-w-0 truncate sm:max-w-48">{current.name}</span>
          )
        }
        footer={
          <>
            {environments.length > 1 && (
              <Command.Item
                value="__sync"
                onSelect={() => {
                  setOpen(false)
                  setSyncing(true)
                }}
                className={itemClass}
              >
                <ArrowDownToLine className="size-4 text-fg-muted" />
                Sync {current.preview ? 'This Environment' : current.name} From…
              </Command.Item>
            )}
            <Command.Item
              value="__new"
              onSelect={() => {
                setOpen(false)
                setCreating(true)
              }}
              className={itemClass}
            >
              <Plus className="size-4 text-fg-muted" />
              New Environment
            </Command.Item>
          </>
        }
      >
        <Command.Group heading="Environments" className={groupClass}>
          {environments.filter((e) => !e.preview).map((e) => (
            <Command.Item
              key={e.id}
              value={`${e.name} ${e.id}`}
              onSelect={() => {
                setOpen(false)
                go(e.id)
              }}
              className={cn(itemClass)}
            >
              <span className="min-w-0 flex-1 truncate">{e.name}</span>
              {e.id === current.id && <Check className="size-4 shrink-0 text-fg-muted" aria-label="Current environment" />}
            </Command.Item>
          ))}
        </Command.Group>
        {environments.some((e) => e.preview) && (
          <Command.Group heading="Pull Requests" className={groupClass}>
            {environments
              .filter((e) => e.preview)
              .map((e) => (
                <Command.Item
                  key={e.id}
                  value={`#${e.preview!.number} ${e.preview!.title} ${e.name} ${e.id}`}
                  onSelect={() => {
                    setOpen(false)
                    go(e.id)
                  }}
                  className={cn(itemClass)}
                >
                  <GitPullRequest className="size-4 shrink-0 text-fg-muted" />
                  <span className="text-fg-muted">#{e.preview!.number}</span>
                  <span className="min-w-0 flex-1 truncate">{e.preview!.title}</span>
                  {e.id === current.id && <Check className="size-4 shrink-0 text-fg-muted" aria-label="Current environment" />}
                </Command.Item>
              ))}
          </Command.Group>
        )}
      </Picker>
      {current.preview && (
        <a
          href={current.preview.url}
          target="_blank"
          rel="noreferrer"
          aria-label={`Pull request #${current.preview.number} on GitHub`}
          title={`${current.preview.headRef} · pull request #${current.preview.number}`}
          className="inline-flex size-8 items-center justify-center rounded-control text-fg-subtle transition-colors hover:bg-surface-2 hover:text-fg"
        >
          <ExternalLink className="size-4" />
        </a>
      )}
      <SyncEnvironmentDialog
        open={syncing}
        onOpenChange={setSyncing}
        projectId={projectId}
        environments={environments}
        target={current}
      />
      <NewEnvironmentDialog
        open={creating}
        onOpenChange={setCreating}
        projectId={projectId}
        environments={environments}
        defaultFrom={current.id}
        onCreated={go}
      />
    </>
  )
}

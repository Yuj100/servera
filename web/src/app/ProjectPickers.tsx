import { useNavigate, useRouterState } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { ArrowDownToLine, Check, ChevronDown, ExternalLink, GitPullRequest, Plus } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ProjectLogo } from '@/components/ProjectLogo'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { NewEnvironmentDialog } from '@/features/project/EnvironmentSwitcher'
import { SyncEnvironmentDialog } from '@/features/project/SyncEnvironmentDialog'
import { cn } from '@/lib/cn'
import { paletteFilter } from '@/lib/paletteFilter'
import { useProjects } from '@/lib/queries'
import type { Environment } from '@/lib/types'

const triggerClass =
  'inline-flex h-9 min-w-0 items-center gap-1.5 rounded-control px-1.5 text-subtitle sm:gap-2 sm:px-2.5 font-semibold text-fg transition-colors hover:bg-surface-2 data-[state=open]:bg-surface-2'

/** A searchable list in a popover: what both pickers in the top bar are. */
function Picker({
  trigger,
  label,
  placeholder,
  children,
  footer,
  open,
  onOpenChange,
}: {
  trigger: ReactNode
  label: string
  placeholder: string
  children: ReactNode
  footer: ReactNode
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  return (
    <PopoverRoot open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger aria-label={label} className={triggerClass}>
        {trigger}
        <ChevronDown className="size-4 shrink-0 text-fg-subtle" />
      </PopoverTrigger>
      <PopoverContent className="w-80">
        <Command filter={paletteFilter} loop>
          <Command.Input
            autoFocus
            placeholder={placeholder}
            className="h-12 w-full border-b border-border bg-transparent px-4 text-lead outline-none placeholder:text-fg-subtle"
          />
          <Command.List className="max-h-80 overflow-y-auto p-1.5">
            <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">Nothing found</Command.Empty>
            {children}
          </Command.List>
          <div className="border-t border-border p-1.5">{footer}</div>
        </Command>
      </PopoverContent>
    </PopoverRoot>
  )
}

const groupClass =
  '[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-1.5 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-fg-subtle'

const itemClass =
  'flex h-9 cursor-default items-center gap-2.5 rounded-control px-2.5 text-lead outline-none select-none data-[selected=true]:bg-surface-3'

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
      placeholder="Find a project…"
      trigger={
        <>
          <ProjectLogo logo={current?.logo} />
          <span className="min-w-0 truncate sm:max-w-56">{name}</span>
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
      search: { ...(location.search as object), env: envId, service: undefined },
    } as never)
  return (
    <>
      <Picker
        open={open}
        onOpenChange={setOpen}
        label={`Environment: ${current.name}. Switch environment`}
        placeholder="Find an environment…"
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

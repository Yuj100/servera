import * as RD from '@radix-ui/react-dialog'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { ArrowLeft, Braces, Clock, CornerDownLeft, FileCode2, Rocket, Search } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Kbd } from '@/components/ui/Kbd'
import { api, errorMessage } from '@/lib/api'
import { paletteFilter } from '@/lib/paletteFilter'
import { CRON_PRESETS } from '@/lib/cron'
import { cn } from '@/lib/cn'
import { repoProvider } from '@/lib/github'
import { GitProviderMark } from '@/components/GitProviderMark'
import { BranchPicker, RepoPicker } from '@/components/RepoPicker'
import { DockerMark, GitReposMark } from '@/components/SourceMarks'
import { keys, stacksQuery, useTemplates } from '@/lib/queries'
import type { CanvasService, CreateServiceInput, Service, Template } from '@/lib/types'
import { StackMark } from '@/components/StackMark'
import type { ServiceTab } from '@/lib/places'
import { NewFunctionForm } from '../functions/NewFunctionForm'
import { nextFreePosition } from './canvasLayout'

type Mode = 'root' | 'repo' | 'image' | 'function'

const COPYLEFT_OR_SOURCE_AVAILABLE = /^(GPL|AGPL|SSPL|BSL|BUSL)/i

export function CommandPalette({
  open,
  onOpenChange,
  projectId,
  environmentId,
  services,
  onCreated,
  onSelectService,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  projectId: string
  environmentId: string
  services: CanvasService[]
  onCreated: (serviceId: string, kind: string, tab?: ServiceTab) => void
  onSelectService: (serviceId: string) => void
}) {
  const [mode, setMode] = useState<Mode>('root')
  // A cron job: the repository or image form, with a schedule.
  const [cron, setCron] = useState(false)
  const [search, setSearch] = useState('')
  const templates = useTemplates()
  const qc = useQueryClient()

  const navigate = useNavigate()
  const close = () => {
    onOpenChange(false)
    setMode('root')
    setCron(false)
    setSearch('')
  }

  const create = useMutation({
    // A form shows a failure itself; the list, which cannot, says it in onError.
    meta: { silent: true },
    mutationFn: async ({ input, deploy, schedule }: { input: CreateServiceInput; deploy: boolean; schedule?: string }): Promise<Service> => {
      const pos = nextFreePosition(services)
      const svc = await api.createService(projectId, { ...input, canvasX: pos.x, canvasY: pos.y })
      if (schedule) {
        // A cron job: the schedule is a setting, set before its first deploy.
        const cfg = await api.config(svc.id, environmentId)
        await api.putConfig(svc.id, environmentId, { ...cfg, deploy: { ...cfg.deploy, cronSchedule: schedule } })
      }
      if (deploy) {
        try {
          await api.deploy(svc.id, environmentId)
        } catch (err) {
          toast.error(`Service created, but the first deploy failed: ${errorMessage(err)}`)
        }
      }
      return svc
    },
    onSuccess: (svc) => {
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
      void qc.invalidateQueries({ queryKey: keys.projects })
      toast.success(`${svc.name} created`)
      close()
      // A function opens on its code.
      onCreated(svc.id, svc.kind, mode === 'function' ? 'code' : undefined)
    },
    onError: (err) => {
      if (mode === 'root') toast.error(errorMessage(err))
    },
  })

  const createBucket = () => {
    if (create.isPending) return
    create.mutate({ input: { template: 'bucket' }, deploy: false }) // the server creates the bucket
  }

  const stacks = useQuery({ ...stacksQuery, enabled: open })
  const stack = useMutation({
    mutationFn: (key: string) => api.createStack(projectId, key),
    onSuccess: (svcs) => {
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
      toast.success(`${svcs.map((s) => s.name).join(' and ')} created`)
      close()
      if (svcs[0]) onCreated(svcs[0].id, svcs[0].kind)
    },
  })

  const createTemplate = (t: Template, version?: string) => {
    if (create.isPending) return
    create.mutate({ input: { template: t.key, version }, deploy: false }) // the server deploys templates itself
  }

  return (
    <RD.Root open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <RD.Portal>
        <RD.Overlay className="fixed inset-0 z-50 bg-overlay backdrop-blur-[6px] animate-fade-in" />
        <RD.Content
          className="fixed top-3 left-1/2 z-50 w-[calc(100vw-1.5rem)] max-w-[640px] sm:top-[14vh] sm:w-[calc(100vw-2rem)] -translate-x-1/2 overflow-hidden rounded-panel bg-material shadow-float backdrop-blur-2xl backdrop-saturate-150 animate-scale-in focus:outline-none"
          aria-describedby={undefined}
        >
          <RD.Title className="sr-only">Create a service</RD.Title>
          {mode === 'root' ? (
            <Command filter={paletteFilter} label="Command palette" loop className="flex flex-col">
              <div className="flex items-center gap-2 border-b border-border px-3.5">
                <Search className="size-4 text-fg-subtle" aria-hidden />
                <Command.Input
                  autoFocus
                  value={search}
                  onValueChange={setSearch}
                  placeholder="Add an app, database or bucket, or go to a service"
                  className="h-14 min-w-0 flex-1 bg-transparent text-title text-fg placeholder:text-fg-subtle focus:outline-none"
                />
                <span className="hidden pointer-fine:contents"><Kbd>Esc</Kbd></span>
              </div>
              <Command.List className="max-h-[min(60dvh,440px)] overflow-y-auto p-1.5">
                <Command.Empty className="px-3 py-8 text-center text-body text-fg-muted">No results.</Command.Empty>
                <Group heading="Apps">
                  <Item value="git repository repo github gitlab gitea forgejo" onSelect={() => setMode('repo')}>
                    <Glyph>
                      <GitReposMark />
                    </Glyph>
                    <span className="flex-1">From a Git Repository</span>
                    <span className="text-xs text-fg-subtle">Builds every push</span>
                  </Item>
                  <Item value="docker image container" onSelect={() => setMode('image')}>
                    <Glyph>
                      <DockerMark className="size-5" />
                    </Glyph>
                    <span className="flex-1">From a Container Image</span>
                    <span className="text-xs text-fg-subtle">Any registry</span>
                  </Item>
                  <Item value="function serverless code typescript javascript python bun node lambda webhook" onSelect={() => setMode('function')}>
                    <Glyph>
                      <Braces className="size-5" />
                    </Glyph>
                    <span className="flex-1">A Function</span>
                    <span className="text-xs text-fg-subtle">Code written here, no repository</span>
                  </Item>
                  <Item
                    value="cron job schedule scheduled task periodic timer"
                    onSelect={() => {
                      setCron(true)
                      setMode('repo')
                    }}
                  >
                    <Glyph>
                      <Clock className="size-5" />
                    </Glyph>
                    <span className="flex-1">A Cron Job</span>
                    <span className="text-xs text-fg-subtle">A repository or image on a schedule</span>
                  </Item>
                  <Item
                    value="docker compose yaml yml file import stack"
                    onSelect={() => {
                      close()
                      void navigate({ to: '/import/compose', search: { project: projectId } })
                    }}
                  >
                    <Glyph>
                      <FileCode2 className="size-5" />
                    </Glyph>
                    <span className="flex-1">From a Docker Compose File</span>
                    <span className="text-xs text-fg-subtle">Every service at once</span>
                  </Item>
                </Group>
                <Group heading="Databases">
                  {templates.isPending && <p className="px-3 py-2 text-body text-fg-muted">Loading templates…</p>}
                  {templates.data?.flatMap((t) => [
                    <Item key={t.key} value={`database ${t.name} ${t.key} ${t.versions?.[0] ?? ''}`} onSelect={() => createTemplate(t)}>
                      <ServiceIcon service={{ template: t.key, icon: t.icon, kind: 'database' }} size="sm" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate">
                          {t.name}
                          {t.versions?.[0] && <span className="ml-1.5 text-fg-subtle">{t.versions[0]}</span>}
                        </span>
                        <span className="block truncate text-xs text-fg-subtle">{t.description}</span>
                      </span>
                      <Badge tone={COPYLEFT_OR_SOURCE_AVAILABLE.test(t.license) ? 'warning' : 'neutral'}>{t.license}</Badge>
                      {create.isPending && create.variables?.input.template === t.key && !create.variables.input.version && (
                        <span className="text-xs text-fg-muted">Creating…</span>
                      )}
                    </Item>,
                    // Older majors, for apps that need one: offered once the person searches.
                    ...(search.trim()
                      ? (t.versions ?? []).slice(1).map((v) => (
                          <Item key={`${t.key}-${v}`} value={`database ${t.name} ${t.key} ${v}`} onSelect={() => createTemplate(t, v)}>
                            <ServiceIcon service={{ template: t.key, icon: t.icon, kind: 'database' }} size="sm" />
                            <span className="min-w-0 flex-1">
                              <span className="block truncate">
                                {t.name} <span className="text-fg-subtle">{v}</span>
                              </span>
                              <span className="block truncate text-xs text-fg-subtle">An earlier major, for apps that need it</span>
                            </span>
                            {create.isPending && create.variables?.input.version === v && <span className="text-xs text-fg-muted">Creating…</span>}
                          </Item>
                        ))
                      : []),
                  ])}
                </Group>
                <Group heading="Templates">
                  {/* The whole catalog once the person searches; until then a few, so Storage and the
                      services below stay in reach. */}
                  {(search.trim() ? stacks.data : stacks.data?.slice(0, 5))?.map((st) => (
                    <Item key={st.key} value={`template stack ${st.name} ${st.category}`} onSelect={() => !stack.isPending && stack.mutate(st.key)}>
                      <StackMark icon={st.icon} className="size-6" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate">{st.name}</span>
                        <span className="block truncate text-xs text-fg-subtle">{st.services.map((s) => s.name).join(' + ')} · {st.description}</span>
                      </span>
                      {stack.isPending && stack.variables === st.key && <span className="text-xs text-fg-muted">Creating…</span>}
                    </Item>
                  ))}
                  {!search.trim() && (stacks.data?.length ?? 0) > 5 && (
                    <p className="px-2.5 py-1.5 text-xs text-fg-subtle">Type to search all {stacks.data?.length} templates</p>
                  )}
                </Group>
                <Group heading="Storage">
                  <Item value="bucket s3 object storage files uploads" onSelect={createBucket}>
                    <ServiceIcon service={{ template: 'bucket', icon: 'bucket', kind: 'bucket' }} size="sm" />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate">Bucket</span>
                      <span className="block truncate text-xs text-fg-subtle">
                        S3-compatible object storage, one bucket per environment
                      </span>
                    </span>
                    {create.isPending && create.variables?.input.template === 'bucket' && (
                      <span className="text-xs text-fg-muted">Creating…</span>
                    )}
                  </Item>
                </Group>
                {services.length > 0 && (
                  <Group heading="Go to service">
                    {services.map(({ service, config }) => (
                      <Item
                        key={service.id}
                        value={`go to ${service.name} ${service.id}`}
                        onSelect={() => {
                          close()
                          onSelectService(service.id)
                        }}
                      >
                        <ServiceIcon service={service} source={config.source} size="sm" />
                        <span className="flex-1">{service.name}</span>
                      </Item>
                    ))}
                  </Group>
                )}
              </Command.List>
              {/* Keys mean nothing without a keyboard. */}
              <div className="hidden items-center gap-3 border-t border-border px-3.5 py-2 text-micro text-fg-subtle pointer-fine:flex">
                <span className="flex items-center gap-1">
                  <Kbd>↑</Kbd>
                  <Kbd>↓</Kbd> navigate
                </span>
                <span className="flex items-center gap-1">
                  <Kbd>
                    <CornerDownLeft className="size-3" />
                  </Kbd>{' '}
                  select
                </span>
              </div>
            </Command>
          ) : mode === 'function' ? (
            <NewFunctionForm
              pending={create.isPending}
              error={create.error ? errorMessage(create.error) : null}
              onBack={() => {
                create.reset()
                setMode('root')
              }}
              onSubmit={(input) => create.mutate({ input, deploy: true })}
            />
          ) : (
            <SourceForm
              key={mode}
              mode={mode}
              cron={cron}
              onModeChange={setMode}
              pending={create.isPending}
              error={create.error ? errorMessage(create.error) : null}
              onBack={() => {
                create.reset()
                setMode('root')
                setCron(false)
              }}
              onSubmit={(input, schedule) => create.mutate({ input, deploy: true, schedule })}
            />
          )}
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}

function Group({ heading, children }: { heading: string; children: React.ReactNode }) {
  return (
    <Command.Group
      heading={heading}
      className="[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-3 [&_[cmdk-group-heading]]:pb-1.5 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-fg-subtle"
    >
      {children}
    </Command.Group>
  )
}

function Item({ value, onSelect, children }: { value: string; onSelect: () => void; children: React.ReactNode }) {
  return (
    <Command.Item
      value={value}
      onSelect={onSelect}
      className="flex min-h-11 cursor-pointer items-center gap-3 rounded-control px-2.5 py-1.5 text-lead text-fg-muted data-[selected=true]:bg-surface-2 data-[selected=true]:text-fg"
    >
      {children}
    </Command.Item>
  )
}

/** An option's icon, bare (no tile behind it), in the same box as the logos below it. */
function Glyph({ children }: { children: React.ReactNode }) {
  return <span className="inline-flex size-6 shrink-0 items-center justify-center">{children}</span>
}

function SourceForm({
  mode,
  cron,
  onModeChange,
  pending,
  error,
  onBack,
  onSubmit,
}: {
  mode: 'repo' | 'image'
  /** A cron job: a schedule, and a choice between a repository and an image. */
  cron: boolean
  onModeChange: (mode: 'repo' | 'image') => void
  pending: boolean
  error: string | null
  onBack: () => void
  onSubmit: (input: CreateServiceInput, schedule?: string) => void
}) {
  const [name, setName] = useState('')
  const [repo, setRepo] = useState('')
  const [branch, setBranch] = useState('')
  const [rootDir, setRootDir] = useState('')
  const [image, setImage] = useState('')
  const [schedule, setSchedule] = useState<string>(CRON_PRESETS[2][1])
  const isRepo = mode === 'repo'
  const valid = (isRepo ? repo.trim().length > 0 : image.trim().length > 0) && (!cron || schedule.trim().length > 0)

  return (
    <form
      className="flex flex-col"
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid) return
        onSubmit({
          name: name.trim() || undefined,
          source: isRepo
            ? {
                type: 'repo',
                repo: repo.trim(),
                branch: branch.trim() || undefined,
                rootDir: rootDir.trim() || undefined,
                autoDeploy: true,
              }
            : { type: 'image', image: image.trim(), autoDeploy: false },
        }, cron ? schedule.trim() : undefined)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Backspace' && (e.target as HTMLInputElement).value === '' && !pending) onBack()
      }}
    >
      <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
        <button
          type="button"
          onClick={onBack}
          aria-label="Back"
          className="inline-flex size-7 items-center justify-center rounded-xs text-fg-muted hover:bg-surface-2 hover:text-fg"
        >
          <ArrowLeft className="size-4" />
        </button>
        <span className="flex items-center gap-2 text-lead font-medium">
          {cron ? <Clock className="size-4" /> : isRepo ? <GitProviderMark provider={repoProvider(repo)} className="size-4" /> : <DockerMark className="size-4" />}
          {cron ? 'A cron job' : isRepo ? 'Deploy a Git repository' : 'Deploy a Docker image'}
        </span>
        {cron && (
          <span className="ml-auto flex rounded-control bg-surface-2 p-0.5" role="radiogroup" aria-label="Runs">
            {(['repo', 'image'] as const).map((m) => (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={mode === m}
                onClick={() => onModeChange(m)}
                className={cn('h-7 rounded-xs px-3 text-caption font-medium', mode === m ? 'bg-surface text-fg shadow-raised' : 'text-fg-muted hover:text-fg')}
              >
                {m === 'repo' ? 'Repository' : 'Image'}
              </button>
            ))}
          </span>
        )}
      </div>
      <div className="flex flex-col gap-4 p-4">
        {isRepo ? (
          <>
            <Field label="Repository" htmlFor="cp-repo">
              <RepoPicker
                id="cp-repo"
                defaultOpen={!repo}
                value={repo}
                onChange={(r, b) => {
                  setRepo(r)
                  setBranch(b ?? '')
                }}
              />
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Branch" htmlFor="cp-branch">
                <BranchPicker id="cp-branch" variant="field" repo={repo} value={branch} onChange={setBranch} />
              </Field>
              <Field label="Root directory" htmlFor="cp-root" hint="For monorepos.">
                <Input id="cp-root" spellCheck={false} placeholder="/" value={rootDir} onChange={(e) => setRootDir(e.target.value)} />
              </Field>
            </div>
          </>
        ) : (
          <Field label="Image" htmlFor="cp-image" hint="Any public image reference, e.g. nginx:1.27 or ghcr.io/owner/app:latest.">
            <Input
              id="cp-image"
              autoFocus
              required
              spellCheck={false}
              placeholder="traefik/whoami:latest"
              value={image}
              onChange={(e) => setImage(e.target.value)}
            />
          </Field>
        )}
        {cron && (
          <Field label="Schedule" htmlFor="cp-schedule" hint="Cron syntax, in UTC. Each run starts the service, which stops when its command ends.">
            <div className="flex flex-col gap-2">
              <Input id="cp-schedule" spellCheck={false} className="font-mono" value={schedule} onChange={(e) => setSchedule(e.target.value)} />
              <div className="flex flex-wrap gap-1.5">
                {CRON_PRESETS.map(([label, expr]) => (
                  <button
                    key={expr}
                    type="button"
                    onClick={() => setSchedule(expr)}
                    className={cn(
                      'h-7 rounded-full px-3 text-caption font-medium transition-colors',
                      schedule === expr ? 'bg-accent text-accent-fg' : 'bg-surface-2 text-fg-muted hover:text-fg',
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
          </Field>
        )}
        <Field label="Service name" htmlFor="cp-name" hint="Optional. Derived from the repository or image if empty.">
          <Input id="cp-name" maxLength={64} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        {error && <ErrorState message={error} />}
      </div>
      <div className="flex items-center justify-between border-t border-border px-4 py-3">
        <span className="flex items-center gap-1.5 text-xs text-fg-subtle">
          {cron ? (
            <>
              <Clock className="size-3.5" aria-hidden /> Runs on its schedule; Run Now in its panel starts one at once.
            </>
          ) : (
            <>
              <Rocket className="size-3.5" aria-hidden /> Deploys to the current environment right away.
            </>
          )}
        </span>
        <Button type="submit" variant="primary" loading={pending} disabled={!valid}>
          {cron ? 'Create Cron Job' : 'Create and Deploy'}
        </Button>
      </div>
    </form>
  )
}

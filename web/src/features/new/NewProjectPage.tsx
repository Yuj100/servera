import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Command } from 'cmdk'
import {
  ArrowLeft,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  Database,
  Download,
  Layers,
  Loader2,
  Sparkles,
  SquareDashed,
  Info,
  FileCode2,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { ServiceIcon } from '@/components/ServiceIcon'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { paletteFilter } from '@/lib/paletteFilter'
import { cn } from '@/lib/cn'
import { keys, stacksQuery, useTemplates } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { repoLabel, repoProvider } from '@/lib/github'
import { GitProviderMark } from '@/components/GitProviderMark'
import { RepoFooter, RepoOptions } from '@/components/RepoPicker'
import { DockerMark, GitReposMark } from '@/components/SourceMarks'
import type { CreateServiceInput, Stack } from '@/lib/types'
import { ImportRailwayDialog } from '../projects/ImportRailwayDialog'
import { MarkBackdrop } from '@/components/MarkField'
import { StackMark } from '@/components/StackMark'

type View = 'root' | 'repo' | 'database' | 'template' | 'image'

const REPO_URL = /^(?:https?:\/\/)?(?:www\.)?github\.com\/([\w.-]+\/[\w.-]+?)(?:\.git)?\/?$/i
/** Another Git server's repository address: https:// (or http:// on a private network), host and a path. */
const OTHER_REPO_URL = /^https?:\/\/(?!(?:www\.)?github\.com\/)[^/\s?#]+\/[^\s?#]+\/[^\s?#]+$/i
const OWNER_NAME = /^[\w.-]+\/[\w.-]+$/
const IMAGE_REF = /^(?:[a-z0-9.-]+(?::\d+)?\/)?[a-z0-9._/-]+(?::[\w.-]+)?(?:@sha256:[0-9a-f]{64})?$/

const IMAGE_EXAMPLES = ['nginx:alpine', 'ghcr.io/owner/app:latest', 'quay.io/owner/app:tag', 'registry.gitlab.com/owner/app:tag', 'traefik/whoami']

const ADJECTIVES = ['amber', 'brisk', 'calm', 'clever', 'crisp', 'gentle', 'golden', 'lively', 'lucky', 'mellow', 'quiet', 'sunny', 'swift', 'tidy', 'vivid', 'witty']
const NOUNS = ['harbor', 'meadow', 'orbit', 'pine', 'river', 'summit', 'canyon', 'comet', 'garden', 'lantern', 'maple', 'prairie', 'reef', 'willow', 'voyage', 'beacon']
const randomName = () => `${ADJECTIVES[Math.floor(Math.random() * ADJECTIVES.length)]}-${NOUNS[Math.floor(Math.random() * NOUNS.length)]}`

/**
 * Starting a project: one palette over the Servera mark, as Railway's. Deploy a repository, a
 * database, a ready-made stack or an image, or start empty; paste a repository or an image and it
 * is offered at once; describe what you want and your AI agent can build it. Every choice creates
 * the project, deploys what was picked and opens it.
 */
export function NewProjectPage() {
  const { current: workspace } = useWorkspace()
  const [view, setView] = useState<View>('root')
  const [query, setQuery] = useState('')
  const [importOpen, setImportOpen] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()

  const go = (v: View, q = '') => {
    setView(v)
    setQuery(q)
  }

  // Creates the project, then what goes in it, then opens it on that service.
  const start = useMutation({
    mutationFn: async ({ name, fill }: { name: string; label: string; fill?: (projectId: string, envId: string) => Promise<string | undefined> }) => {
      const { project, environment } = await api.createProject({ name, workspaceId: workspace?.id })
      let service: string | undefined
      try {
        service = await fill?.(project.id, environment.id)
      } catch (err) {
        toast.error(`The project was created, but adding to it failed: ${errorMessage(err)}`)
      }
      return { project: project.id, env: environment.id, service }
    },
    onSuccess: ({ project, env, service }) => {
      void qc.invalidateQueries({ queryKey: keys.projects })
      void navigate({ to: '/projects/$projectId', params: { projectId: project }, search: { env, service } })
    },
  })
  const busy = start.isPending ? start.variables?.label : undefined

  const service = (input: CreateServiceInput) => async (projectId: string, envId: string) => {
    const svc = await api.createService(projectId, input)
    if (input.source) await api.deploy(svc.id, envId)
    return svc.id
  }
  const deployRepo = (repo: string, branch?: string) =>
    start.mutate({
      name: repo.split('/').pop()!.replace(/\.git$/, ''),
      label: `repo:${repo}`,
      fill: service({ source: { type: 'repo', repo, branch, autoDeploy: true } }),
    })
  const deployImage = (image: string) =>
    start.mutate({
      name: image.split('/').pop()!.split(/[:@]/)[0],
      label: `image:${image}`,
      fill: service({ source: { type: 'image', image, autoDeploy: false } }),
    })
  const deployDatabase = (key: string, name: string, version?: string) =>
    start.mutate({ name: name.toLowerCase(), label: `db:${key}:${version ?? ''}`, fill: service({ template: key, version }) })
  const deployStack = (st: Stack) =>
    start.mutate({
      name: st.key,
      label: `stack:${st.key}`,
      fill: async (projectId) => (await api.createStack(projectId, st.key))[0]?.id,
    })

  return (
    <div className="relative h-full overflow-hidden">
      <MarkBackdrop />
      <div className="relative flex h-full items-start justify-center px-6 pt-[18vh]">
        <div className="w-full max-w-[460px] overflow-hidden rounded-panel bg-material shadow-[0_0_0_1px_var(--border-strong),0_24px_64px_-20px_rgb(0_0_0/0.5)] backdrop-blur-2xl backdrop-saturate-150 animate-scale-in">
          <h1 className="sr-only">New project</h1>
          {view === 'root' && (
            <RootView
              query={query}
              setQuery={setQuery}
              busy={busy}
              go={go}
              onRepo={deployRepo}
              onImage={deployImage}
              onBucket={() => start.mutate({ name: 'storage', label: 'bucket', fill: service({ template: 'bucket' }) })}
              onEmpty={() => start.mutate({ name: randomName(), label: 'empty' })}
              onImport={() => setImportOpen(true)}
              onCompose={() => void navigate({ to: '/import/compose' })}
            />
          )}
          {view === 'repo' && <RepoView query={query} setQuery={setQuery} busy={busy} back={() => go('root')} onPick={deployRepo} />}
          {view === 'database' && <DatabaseView query={query} setQuery={setQuery} busy={busy} back={() => go('root')} onPick={deployDatabase} />}
          {view === 'template' && <TemplateView query={query} setQuery={setQuery} busy={busy} back={() => go('root')} onPick={deployStack} />}
          {view === 'image' && <ImageView query={query} setQuery={setQuery} busy={busy} back={() => go('root')} onDeploy={deployImage} />}
        </div>
      </div>
      <ImportRailwayDialog open={importOpen} onOpenChange={setImportOpen} />
    </div>
  )
}

interface ViewProps {
  query: string
  setQuery: (q: string) => void
  busy?: string
}

function RootView({
  query,
  setQuery,
  busy,
  go,
  onRepo,
  onImage,
  onBucket,
  onEmpty,
  onImport,
  onCompose,
}: ViewProps & {
  go: (v: View, q?: string) => void
  onRepo: (repo: string) => void
  onImage: (image: string) => void
  onBucket: () => void
  onEmpty: () => void
  onImport: () => void
  onCompose: () => void
}) {
  const q = query.trim()
  // GitHub's address or owner/name, or another Git server's repository address (ADR 0044).
  const url = REPO_URL.exec(q)?.[1] ?? (OTHER_REPO_URL.test(q) ? q.replace(/\/+$/, '') : undefined)
  const ownerName = !url && OWNER_NAME.test(q) ? q : undefined
  const image = !url && q.length > 1 && !q.includes(' ') && IMAGE_REF.test(q) && (q.includes(':') || q.includes('/')) ? q : undefined
  const prose = q.includes(' ') && !url
  const [copied, setCopied] = useState(false)
  // A template is found by its name from here too: the catalog says which there are (ADR 0040).
  const stacks = useQuery(stacksQuery)
  const templateWords = (stacks.data ?? []).map((st) => `${st.name} ${st.key}`).join(' ')
  return (
    <Command filter={paletteFilter} label="New project" loop shouldFilter={!url && !image}>
      <PaletteInput icon={<Sparkles className="size-4" />} value={query} onChange={setQuery} placeholder="Describe your project, or paste a repository or image" />
      <Command.List className="max-h-[min(60vh,460px)] overflow-y-auto p-1.5">
        {(url || ownerName) && (
          <Row
            value={`deploy-repo ${q}`}
            icon={<GitProviderMark provider={repoProvider(url ?? ownerName)} className="size-4" />}
            busy={busy === `repo:${url ?? ownerName}`}
            onSelect={() => onRepo(url ?? ownerName!)}
          >
            Deploy <span className="font-medium">{repoLabel(url ?? ownerName)}</span>
            {repoProvider(url ?? ownerName) === 'github' && ' from GitHub'}
          </Row>
        )}
        {image && (
          <Row value={`deploy-image ${q}`} icon={<DockerMark className="size-5" />} busy={busy === `image:${image}`} onSelect={() => onImage(image)}>
            Deploy the <span className="font-medium">{image}</span> image
          </Row>
        )}
        <Row value="git repository repo github gitlab gitea forgejo source code" icon={<GitReposMark className="size-5" />} more onSelect={() => go('repo', url || ownerName ? '' : q)}>
          Git Repository
        </Row>
        <Row value="database postgres postgresql mysql mariadb redis valkey mongodb" icon={<Database className="size-4" />} more onSelect={() => go('database')}>
          Database
        </Row>
        <Row value={`template stack app ${templateWords}`} icon={<Layers className="size-4" />} more onSelect={() => go('template')}>
          Template
        </Row>
        <Row value="docker image container registry" icon={<DockerMark className="size-5" />} more onSelect={() => go('image', image ?? '')}>
          Docker Image
        </Row>
        <Row value="bucket storage s3 files object" icon={<ServiceIcon service={{ template: 'bucket', icon: 'bucket', kind: 'bucket' }} size="sm" className="size-4 bg-transparent" />} busy={busy === 'bucket'} onSelect={onBucket}>
          Bucket
        </Row>
        <Row value="docker compose yaml yml file import stack" icon={<FileCode2 className="size-4" />} more onSelect={onCompose}>
          Docker Compose
        </Row>
        <Row value="import railway move migrate" icon={<Download className="size-4" />} onSelect={onImport}>
          Import from Railway
        </Row>
        <Row value="empty project blank" icon={<SquareDashed className="size-4" />} busy={busy === 'empty'} onSelect={onEmpty}>
          Empty Project
        </Row>
        {prose && (
          <Command.Group
            heading="Or let your AI agent build it"
            className="[&_[cmdk-group-heading]]:px-2.5 [&_[cmdk-group-heading]]:pt-3 [&_[cmdk-group-heading]]:pb-1.5 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-fg-subtle"
            forceMount
          >
            <Row
              value={`agent ${q}`}
              forceMount
              icon={<Bot className="size-4" />}
              onSelect={() => {
                void copyText(agentPrompt(window.location.origin, q), 'Prompt', {
                  next: 'paste it into your AI agent',
                  action: { label: 'Set up an agent', onClick: () => (window.location.href = '/settings/agents') },
                }).then(setCopied)
              }}
            >
              {copied ? 'Copied the prompt' : 'Copy a prompt for your agent'}
              <span className="ml-1.5 truncate text-fg-subtle">“{q}”</span>
            </Row>
          </Command.Group>
        )}
      </Command.List>
    </Command>
  )
}

function RepoView({ query, setQuery, busy, back, onPick }: ViewProps & { back: () => void; onPick: (repo: string, branch?: string) => void }) {
  return (
    <Command filter={paletteFilter} label="Repositories" loop>
      <PaletteInput back={back} value={query} onChange={setQuery} placeholder="Search repositories, or paste an address" />
      <Command.List className="max-h-[min(60vh,460px)] overflow-y-auto p-1.5">
        <RepoOptions query={query} verb="Deploy" busy={busy?.startsWith('repo:') ? busy.slice(5) : undefined} onPick={onPick} />
      </Command.List>
      <RepoFooter />
    </Command>
  )
}

function DatabaseView({ query, setQuery, busy, back, onPick }: ViewProps & { back: () => void; onPick: (key: string, name: string, version?: string) => void }) {
  const templates = useTemplates()
  return (
    <Command filter={paletteFilter} label="Databases" loop>
      <PaletteInput back={back} value={query} onChange={setQuery} placeholder="Choose a database" />
      <Command.List className="max-h-[min(60vh,460px)] overflow-y-auto p-1.5">
        {templates.isPending && <Note>Loading…</Note>}
        <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">No database matches.</Command.Empty>
        {templates.data?.flatMap((t) => [
          <Row
            key={t.key}
            value={`${t.name} ${t.key} ${t.versions?.[0] ?? ''}`}
            icon={<ServiceIcon service={{ template: t.key, icon: t.icon, kind: 'database' }} size="sm" className="size-5 bg-transparent" />}
            busy={busy === `db:${t.key}:`}
            onSelect={() => onPick(t.key, t.name)}
            trailing={t.versions?.[0] && <span className="text-micro text-fg-subtle">{t.versions[0]}</span>}
          >
            {t.name}
          </Row>,
          // Earlier versions, once the person searches for one.
          ...(query.trim()
            ? (t.versions ?? []).slice(1).map((v) => (
                <Row
                  key={`${t.key}-${v}`}
                  value={`${t.name} ${t.key} ${v}`}
                  icon={<ServiceIcon service={{ template: t.key, icon: t.icon, kind: 'database' }} size="sm" className="size-5 bg-transparent" />}
                  busy={busy === `db:${t.key}:${v}`}
                  onSelect={() => onPick(t.key, t.name, v)}
                  trailing={<span className="text-micro text-fg-subtle">{v}</span>}
                >
                  {t.name}
                </Row>
              ))
            : []),
        ])}
      </Command.List>
    </Command>
  )
}

function TemplateView({ query, setQuery, busy, back, onPick }: ViewProps & { back: () => void; onPick: (st: Stack) => void }) {
  const stacks = useQuery(stacksQuery)
  const [category, setCategory] = useState<string>()
  const all = stacks.data ?? []
  // Categories in alphabetical order, each with its templates by name; a chosen one narrows the list
  // and the search still runs over names, categories and descriptions.
  const categories = [...new Set(all.map((st) => st.category))].sort((a, b) => a.localeCompare(b))
  const shown = categories.filter((c) => !category || c === category)
  const item = (st: Stack) => (
    <Command.Item
      key={st.key}
      value={`${st.name} ${st.key} ${st.category} ${st.description}`}
      onSelect={() => !busy && onPick(st)}
      className="flex cursor-pointer items-start gap-3 rounded-control px-3 py-2.5 data-[selected=true]:bg-surface-2"
    >
      <StackMark icon={st.icon} className="mt-0.5 size-6" />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2 text-lead font-medium">
          {st.name}
          {busy === `stack:${st.key}` && <Loader2 className="size-3.5 animate-spin text-fg-muted" />}
        </span>
        <span className="mt-0.5 block text-caption leading-snug text-fg-muted">{st.description}</span>
        <span className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-micro text-fg-subtle">
          <span>{st.services.map((s) => s.name).join(' + ')}</span>
          <span>{st.license}</span>
        </span>
      </span>
    </Command.Item>
  )
  return (
    <Command filter={paletteFilter} label="Templates" loop>
      <PaletteInput
        back={back}
        value={query}
        onChange={setQuery}
        placeholder={all.length ? `Search ${all.length} templates` : 'Search templates'}
        trailing={
          categories.length > 1 && (
            // One menu however many categories there are, so the list never moves down as they grow.
            <MenuRoot>
              <MenuTrigger
                className={cn(
                  'inline-flex h-7 shrink-0 items-center gap-1 rounded-xs px-2 text-caption transition-colors outline-none',
                  'hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-accent/30 data-[state=open]:bg-surface-2',
                  category ? 'font-medium text-fg' : 'text-fg-muted',
                )}
              >
                {category ?? 'All categories'}
                <ChevronDown className="size-3.5 text-fg-subtle" />
              </MenuTrigger>
              <MenuContent className="max-h-[min(50vh,360px)] overflow-y-auto">
                <CategoryItem name="All categories" count={all.length} on={!category} onSelect={() => setCategory(undefined)} />
                <MenuSeparator />
                {categories.map((c) => (
                  <CategoryItem key={c} name={c} count={all.filter((st) => st.category === c).length} on={category === c} onSelect={() => setCategory(c)} />
                ))}
              </MenuContent>
            </MenuRoot>
          )
        }
      />
      <Command.List className="max-h-[min(60vh,500px)] overflow-y-auto p-1.5">
        {stacks.isPending && <Note>Loading…</Note>}
        <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">No template matches.</Command.Empty>
        {shown.map((c) => (
          <Command.Group
            key={c}
            heading={category ? undefined : c}
            className="[&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:pt-3 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-micro [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-fg-subtle"
          >
            {all
              .filter((st) => st.category === c)
              .sort((a, b) => a.name.localeCompare(b.name))
              .map(item)}
          </Command.Group>
        ))}
      </Command.List>
    </Command>
  )
}

function CategoryItem({ name, count, on, onSelect }: { name: string; count: number; on: boolean; onSelect: () => void }) {
  return (
    <MenuItem onSelect={onSelect} icon={<Check className={cn(!on && 'invisible')} />}>
      <span className="flex-1">{name}</span>
      <span className="pl-4 text-micro tabular-nums opacity-60">{count}</span>
    </MenuItem>
  )
}

function ImageView({ query, setQuery, busy, back, onDeploy }: ViewProps & { back: () => void; onDeploy: (image: string) => void }) {
  const q = query.trim()
  const valid = q.length > 0 && IMAGE_REF.test(q)
  return (
    <div>
      <PaletteInput
        back={back}
        value={query}
        onChange={setQuery}
        placeholder="nginx:alpine"
        onEnter={() => valid && !busy && onDeploy(q)}
        trailing={busy === `image:${q}` ? <Loader2 className="size-4 animate-spin text-fg-muted" /> : undefined}
      />
      <div className="flex flex-col gap-2 p-2">
        <p
          className={cn(
            'flex items-center gap-2 rounded-control px-3 py-2.5 text-body',
            q && !valid ? 'bg-warning-soft text-warning' : 'bg-surface-2/70 text-fg-muted',
          )}
        >
          {q && !valid ? 'Not an image reference' : valid ? (
            <>
              Press Enter to deploy <span className="font-mono text-fg">{q}</span>
            </>
          ) : (
            'Enter an image from Docker Hub or any public registry'
          )}
          <Tooltip content="The image is pulled on the server and pinned by digest; private registries are not supported yet.">
            <Info className="ml-auto size-3.5 shrink-0" />
          </Tooltip>
        </p>
        <div className="rounded-control bg-surface-2/40 px-3 py-2.5">
          <p className="mb-1.5 text-caption font-medium text-fg-muted">Examples</p>
          <ul className="flex flex-col">
            {IMAGE_EXAMPLES.map((ex) => (
              <li key={ex}>
                <button type="button" onClick={() => setQuery(ex)} className="py-0.5 font-mono text-caption text-fg-muted transition-colors hover:text-fg">
                  {ex}
                </button>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </div>
  )
}

function PaletteInput({
  icon,
  back,
  value,
  onChange,
  placeholder,
  onEnter,
  trailing,
}: {
  icon?: ReactNode
  back?: () => void
  value: string
  onChange: (v: string) => void
  placeholder: string
  onEnter?: () => void
  trailing?: ReactNode
}) {
  const field = 'h-12 flex-1 bg-transparent text-subtitle text-fg placeholder:text-fg-subtle focus:outline-none'
  return (
    <div className="flex items-center gap-2.5 border-b border-border px-3.5">
      {back ? (
        <button type="button" onClick={back} aria-label="Back" className="inline-flex size-7 items-center justify-center rounded-xs text-fg-muted hover:bg-surface-2 hover:text-fg">
          <ArrowLeft className="size-4" />
        </button>
      ) : (
        <span className="text-fg-subtle">{icon}</span>
      )}
      {onEnter ? (
        <input
          autoFocus
          spellCheck={false}
          className={cn(field, 'font-mono text-lead')}
          value={value}
          placeholder={placeholder}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') onEnter()
            if (e.key === 'Escape' || (e.key === 'Backspace' && !value)) back?.()
          }}
        />
      ) : (
        <Command.Input
          autoFocus
          value={value}
          onValueChange={onChange}
          placeholder={placeholder}
          className={field}
          onKeyDown={(e) => {
            if (back && (e.key === 'Escape' || (e.key === 'Backspace' && !value))) {
              e.preventDefault()
              back()
            }
          }}
        />
      )}
      {trailing}
    </div>
  )
}

function Row({
  value,
  icon,
  more,
  busy,
  forceMount,
  trailing,
  onSelect,
  children,
}: {
  value: string
  icon: ReactNode
  more?: boolean
  busy?: boolean
  forceMount?: boolean
  trailing?: ReactNode
  onSelect: () => void
  children: ReactNode
}) {
  return (
    <Command.Item
      value={value}
      forceMount={forceMount}
      onSelect={onSelect}
      className="flex h-10 cursor-pointer items-center gap-3 rounded-control px-2.5 text-lead text-fg-muted data-[selected=true]:bg-surface-2 data-[selected=true]:text-fg"
    >
      <span className="flex size-5 shrink-0 items-center justify-center">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{children}</span>
      {busy ? <Loader2 className="size-4 animate-spin" /> : trailing}
      {more && <ChevronRight className="size-4 text-fg-subtle" />}
    </Command.Item>
  )
}

function Note({ children }: { children: ReactNode }) {
  return <p className="px-3 py-3 text-caption leading-relaxed text-fg-muted">{children}</p>
}

/** A prompt that has an AI agent build what was described, on this installation. */
function agentPrompt(origin: string, description: string): string {
  return [
    `Build this and deploy it on Servera (${origin}): ${description}`,
    '',
    `1. Install the Servera CLI: \`curl -fsSL ${origin}/cli/install.sh | sh\``,
    `2. Sign in: \`servera login ${origin}\`. Tell me the code it shows; I approve it in the browser.`,
    '3. Add its MCP server for yourself: `servera mcp install` (or `--agent <yours>`), then reload your tools.',
    '4. Write the code, then with the servera tools create a project, add the databases it needs, set its variables, deploy it, give it a domain, and tell me the URL.',
    'Ask me before deleting anything.',
  ].join('\n')
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useRouter, useSearch } from '@tanstack/react-router'
import { ChevronLeft, Ellipsis } from 'lucide-react'
import { useEffect, useEffectEvent, useRef, useState, type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { toast } from 'sonner'
import { CheckRow } from '@/components/CheckRow'
import { Page } from '@/components/Page'
import { EmptyRow, Group, Groups, Row } from '@/components/Pane'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Input, Switch } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { arrive } from '@/features/add/arrive'
import { OnlyLooking } from '@/features/add/OnlyLooking'
import { useMayAdd } from '@/features/add/useMayAdd'
import { ImportPill, ProjectName } from '@/features/compose/ImportPill'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { dnsState } from '@/lib/domainState'
import { pluralize } from '@/lib/format'
import { repoProvider } from '@/lib/github'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { githubQuery, keys, useIsAdmin } from '@/lib/queries'
import type { ImportPlan, RailwayProject } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { TokenField } from './TokenField'
import { chosen, names, nothingLeftOut, toggled, whatComes, type Coming, type LeftOut } from './whatComes'

/** Lists longer than this get what a long list needs: a search, a way to start from nothing. */
const LONG = 10

/**
 * Moving from Railway, one question at a time: the token, the project, what of it comes over. Each
 * is an entry of the browser's history, so Back asks the one before. Railway is only read, and
 * nothing is made here until Import.
 */
export function ImportRailwayPage() {
  const { step } = useSearch({ strict: false }) as { step?: 'project' | 'review' }
  const mayAdd = useMayAdd()
  const navigate = useNavigate()
  const router = useRouter()
  const qc = useQueryClient()

  const [token, setToken] = useState('')
  const [project, setProject] = useState<RailwayProject>()
  const [left, setLeft] = useState<LeftOut>(() => nothingLeftOut(undefined))
  const [copyData, setCopyData] = useState(true)

  const ask = (next: 'project' | 'review') => void navigate({ to: '/import/railway', search: { step: next } })
  const choose = (p: RailwayProject) => {
    if (p.id !== project?.id) {
      setProject(p)
      setLeft(nothingLeftOut(p))
    }
    ask('review')
  }
  const list = useMutation({
    mutationFn: (t: string) => api.railwayProjects(t),
    // The question shows a failure itself.
    meta: { silent: true },
    onSuccess: (ps) => {
      qc.removeQueries({ queryKey: planKey() })
      if (ps.length === 1) choose(ps[0])
      else if (ps.length > 0) ask('project')
    },
  })
  const projects = list.data
  const at = step === 'review' && project ? 'review' : step && projects ? 'project' : 'token'

  // The answers are kept nowhere: a page opened in the middle starts at its first question.
  const lost = !!step && at === 'token'
  useEffect(() => {
    if (lost) void navigate({ to: '/import/railway', search: {}, replace: true })
  }, [lost, navigate])

  const back = () => router.history.back()
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== 'Escape' || e.defaultPrevented || overlayOpen()) return
    if (at === 'token') return void (!token && navigate({ to: '/new' }))
    if (!isTypingTarget(e.target)) back()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  if (!mayAdd) {
    return (
      <Page width="wide">
        <h1 className="sr-only">Move from Railway</h1>
        <OnlyLooking />
      </Page>
    )
  }
  if (at === 'review') {
    return <Review key={project!.id} token={token} project={project!} left={left} onLeave={setLeft} copyData={copyData} onCopyData={setCopyData} onBack={back} />
  }
  if (at === 'project') return <Projects projects={projects!} onBack={back} onChoose={choose} />
  return (
    <Question title="Move from Railway" line="Your apps keep running there until you switch" narrow>
      <form
        className="flex flex-col gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          list.mutate(token.trim())
        }}
      >
        <TokenField
          value={token}
          onChange={(v) => {
            setToken(v)
            list.reset()
          }}
          error={list.error ? errorMessage(list.error) : projects?.length === 0 ? 'This token sees no projects: choose their workspace when you create one' : undefined}
          note="Kept encrypted, and forgotten when the move is finished"
          autoFocus={!window.matchMedia('(pointer: coarse)').matches}
        />
        <Button type="submit" variant="primary" size="lg" className="w-full" loading={list.isPending} disabled={!token.trim()}>
          Continue
        </Button>
      </form>
    </Question>
  )
}

/** One question: what it asks, in the same place every time, and under it the answers. */
function Question({
  title,
  line,
  narrow,
  onBack,
  action,
  children,
  foot,
}: {
  title: string
  line?: string
  /** A field, not a list. */
  narrow?: boolean
  onBack?: () => void
  action?: ReactNode
  children?: ReactNode
  foot?: ReactNode
}) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    // Where nothing asks for the keyboard, it starts at the new question.
    if (document.activeElement === document.body) heading.current?.focus({ preventScroll: true })
  }, [])
  return (
    <div className="relative h-full">
      <div className="h-full overflow-y-auto overscroll-contain">
        <div className="mx-auto w-full max-w-[600px] px-5 pt-8 pb-(--foot) sm:px-8 sm:pt-[9vh]">
          <header className="relative flex min-h-9 items-center justify-center px-10">
            {onBack && (
              <IconButton label="Back" tooltip={false} onClick={onBack} className="absolute left-0 -ml-2">
                <ChevronLeft className="size-5" />
              </IconButton>
            )}
            <h1 ref={heading} tabIndex={-1} className="min-w-0 text-center text-heading leading-tight font-semibold tracking-[-0.025em] text-balance outline-none">
              {title}
            </h1>
            {action && <span className="absolute right-0 -mr-2">{action}</span>}
          </header>
          {line && <p className="mt-2 text-center text-lead text-balance text-fg-muted">{line}</p>}
          <div className={cn('mt-8 animate-rise', narrow && 'mx-auto max-w-[340px]')}>{children}</div>
        </div>
      </div>
      {foot}
    </div>
  )
}

function Projects({ projects, onBack, onChoose }: { projects: RailwayProject[]; onBack: () => void; onChoose: (p: RailwayProject) => void }) {
  const [query, setQuery] = useState('')
  const all = [...projects].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
  const shown = all.filter((p) => p.name.toLowerCase().includes(query.trim().toLowerCase()))
  // Two of the same name are told apart by their size.
  const twin = (p: RailwayProject) => all.some((x) => x.id !== p.id && x.name === p.name)
  return (
    <Question title="Choose a Project" onBack={onBack}>
      {all.length > LONG && (
        <Input
          type="text"
          inputMode="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && shown.length === 1) onChoose(shown[0])
            if (e.key === 'Escape' && !query) onBack()
          }}
          aria-label="Search projects"
          placeholder="Search"
          autoComplete="off"
          className="mb-3"
        />
      )}
      <Group>
        {shown.map((p) => (
          <Row key={p.id} title={p.name} value={twin(p) ? pluralize(p.services, 'service') : undefined} onPress={() => onChoose(p)} />
        ))}
        {shown.length === 0 && <EmptyRow>No project by that name</EmptyRow>}
      </Group>
    </Question>
  )
}

/** The plan of one project, without its token: a key is kept, and shown to tools. */
const planKey = (projectId?: string) => ['railway-plan', ...(projectId ? [projectId] : [])]

function Review({
  token,
  project,
  left,
  onLeave,
  copyData,
  onCopyData,
  onBack,
}: {
  token: string
  project: RailwayProject
  left: LeftOut
  onLeave: Dispatch<SetStateAction<LeftOut>>
  copyData: boolean
  onCopyData: (v: boolean) => void
  onBack: () => void
}) {
  const { current: workspace } = useWorkspace()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const plan = useQuery({
    queryKey: planKey(project.id),
    queryFn: () => api.railwayPlan({ token, projectId: project.id }),
    retry: false,
    staleTime: 60_000,
  })
  const { history } = useRouter()
  const [{ __TSR_key: visit }] = useState(history.location.state)
  /** Whether the page is still open. */
  const here = () => history.location.state.__TSR_key === visit
  const run = useMutation({
    mutationFn: (deploy: boolean) =>
      api.railwayImport({ token, projectId: project.id, ...chosen(plan.data!, left), deploy, copyData: deploy && copyData && copies, workspaceId: workspace?.id }),
    onSuccess: (res) => {
      // What went wrong while it was made was not in the plan.
      const known = new Set(remarks(plan.data!))
      const added = remarks(res.plan).filter((r) => !known.has(r))
      if (added.length > 0) toast.warning(added.join('\n'), { duration: 20_000, className: 'whitespace-pre-line' })
      void qc.invalidateQueries({ queryKey: keys.projects })
      // Under way until the project is there, so that nothing is pressed again.
      const waited = here()
      return arrive(waited, res.project.name, () => navigate({ to: '/projects/$projectId', params: { projectId: res.project.id }, search: { env: res.environment.id }, replace: waited }))
    },
    onError: (err) => {
      if (!here()) toast.error(`${project.name} was not imported: ${errorMessage(err)}`)
    },
    // The pill says a failure itself.
    meta: { silent: true },
  })

  const { services, databases, domains } = plan.data ? whatComes(plan.data, left) : { services: [], databases: [], domains: [] }
  const coming = [...services, ...databases].filter((s) => s.comes)
  const copies = databases.some((d) => d.comes && d.plan.dataCopy)
  // Known before the plan is read; the main one first, as the plan has them.
  const environments = [...project.environments].sort((a, b) => Number(b.name === 'production') - Number(a.name === 'production'))
  const leave = (what: keyof LeftOut, key: string) => onLeave((l) => ({ ...l, [what]: toggled(l[what], key) }))

  return (
    <Question
      title="What Comes Over"
      onBack={onBack}
      action={
        coming.length > 0 && (
          <MenuRoot>
            <MenuTrigger asChild>
              <IconButton label="More" tooltip={false}>
                <Ellipsis className="size-[18px]" />
              </IconButton>
            </MenuTrigger>
            <MenuContent align="end">
              <MenuItem disabled={run.isPending} onSelect={() => run.mutate(false)}>
                Import Without Deploying
              </MenuItem>
            </MenuContent>
          </MenuRoot>
        )
      }
      foot={
        plan.data &&
        plan.data.environments.some((e) => e.services.length > 0) && (
          <ImportPill project={<ProjectName>{plan.data.projectName}</ProjectName>} count={coming.length} run={run} onImport={() => run.mutate(true)} />
        )
      }
    >
      {plan.isError ? (
        <PageError title="The project could not be read" message={errorMessage(plan.error)} onRetry={() => void plan.refetch()} />
      ) : (
        <div inert={run.isPending}>
          <Groups>
            {environments.length > 1 && (
              <Group title="Environments">
                {environments.map((e) => (
                  <CheckRow key={e.id} checked={!left.environments.has(e.id)} onChange={() => leave('environments', e.id)} title={e.name} />
                ))}
              </Group>
            )}
            {plan.isPending && (
              <Group title="Services" className="animate-appear">
                <SkeletonRows rows={Math.min(Math.max(project.services, 1), 8)} mark />
              </Group>
            )}
            {services.length > 0 && (
              <Group title="Services" action={<AllOrNone list={services} onLeave={onLeave} />}>
                {services.map((s) => (
                  <ServiceRow key={s.id} of={s} onChange={() => leave('services', s.id)} />
                ))}
                {coming.some((s) => s.plan.config.source.type === 'repo' && repoProvider(s.plan.config.source.repo) === 'github') && <GitHubRow />}
              </Group>
            )}
            {databases.length > 0 && (
              <Group title="Databases">
                {databases.map((s) => (
                  <ServiceRow key={s.id} of={s} onChange={() => leave('services', s.id)} />
                ))}
                {databases.some((d) => d.plan.dataCopy) && (
                  <Row title="Copy the data" note={copyData ? 'Opens each to the internet, behind its password, until it is copied' : 'The databases start empty'}>
                    <Switch checked={copyData && copies} disabled={!copies} onChange={onCopyData} label="Copy the data" />
                  </Row>
                )}
              </Group>
            )}
            {domains.length > 0 && (
              <Group title="Domains">
                {domains.map((d) => (
                  <CheckRow
                    key={d.hostname}
                    checked={d.comes}
                    disabled={d.fixed}
                    onChange={() => leave('domains', d.hostname)}
                    title={d.hostname}
                    value={d.taken ? 'On this Servera already' : dnsState(d.state, d.provider).label}
                  />
                ))}
              </Group>
            )}
            {plan.data && !plan.data.environments.some((e) => e.services.length > 0) && (
              <Group>
                <EmptyRow>{plan.data.projectName} has no services</EmptyRow>
              </Group>
            )}
          </Groups>
        </div>
      )}
    </Question>
  )
}

function ServiceRow({ of: s, onChange }: { of: Coming; onChange: () => void }) {
  const missed = !s.comes && s.usedBy.length > 0
  return (
    <CheckRow
      checked={s.comes}
      onChange={onChange}
      lead={<ServiceIcon service={{ kind: s.plan.kind, template: s.plan.template ?? '', icon: s.plan.template ?? '' }} source={s.plan.config.source} size="sm" />}
      title={s.name}
      note={s.remarks.length > 0 && s.remarks.map((r) => <span key={r} className="block">{r}</span>)}
      value={missed ? `${names(s.usedBy)} ${s.usedBy.length > 1 ? 'use' : 'uses'} it` : [s.only.length > 0 && `Only in ${names(s.only)}`, s.plan.becomes].filter(Boolean).join(' · ')}
      tone={missed ? 'warning' : undefined}
    />
  )
}

/** Of a long list, a person may want only two. */
function AllOrNone({ list, onLeave }: { list: Coming[]; onLeave: Dispatch<SetStateAction<LeftOut>> }) {
  if (list.length <= LONG) return null
  const none = list.every((s) => !s.comes)
  const press = () =>
    onLeave((l) => {
      const services = new Set(l.services)
      list.forEach((s) => (none ? services.delete(s.id) : services.add(s.id)))
      return { ...l, services }
    })
  return (
    <Button variant="ghost" size="sm" onClick={press}>
      {none ? 'Select All' : 'Deselect All'}
    </Button>
  )
}

/** Its repositories are read through GitHub; a private one cannot be built before it is connected. */
function GitHubRow() {
  const github = useQuery(githubQuery)
  const isAdmin = useIsAdmin()
  if (!github.data || github.data.configured || github.data.staticToken) return null
  return (
    <Row title="GitHub is not connected" note="Private repositories cannot be built" tone="warning">
      {isAdmin && (
        <Button size="sm" onClick={() => window.open('/settings/sources', '_blank', 'noopener')}>
          Connect…
        </Button>
      )}
    </Row>
  )
}

const remarks = (p: ImportPlan) => p.environments.flatMap((e) => e.services.flatMap((s) => s.warnings.map((w) => `${s.name}: ${w}`)))

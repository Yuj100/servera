import { useMutation, useMutationState, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useRouter, useSearch, type LinkProps } from '@tanstack/react-router'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { MarkLoader } from '@/app/Logo'
import { Page } from '@/components/Page'
import { arrive } from '@/features/add/arrive'
import { OnlyLooking } from '@/features/add/OnlyLooking'
import { useMayAdd } from '@/features/add/useMayAdd'
import { changesPill } from '@/features/project/changesPill'
import { atEdge, BackArrow } from '@/components/ui/BackArrow'
import { Button } from '@/components/ui/Button'
import { Segmented } from '@/components/ui/Tabs'
import { api, errorMessage, isApiError } from '@/lib/api'
import { isAway } from '@/lib/away'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { useMediaQuery } from '@/lib/mediaQuery'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { keys, useProject } from '@/lib/queries'
import type { ComposeChoice, ComposePreview, ComposeRequest } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { COMPOSE_HANDOFF, missingImage } from './composeText'
import { EXAMPLE } from './example'
import { showLine } from './editing'
import { FileEditor } from './FileEditor'
import { FileValues } from './FileValues'
import { ImportPill, ProjectName } from './ImportPill'
import { PlanMap } from './PlanMap'
import { PlannedServiceDialog } from './PlannedServiceDialog'
import { isGone, leftOut, readProblem, whyNot, type Problem } from './problem'
import { projectName } from './projectName'
import { answers, linkIn, typedOnly, unanswered } from './values'

const MAX = 256 * 1024
const IMPORT = 'compose-import'

/** An import as it was begun: whoever leaves the page and comes back to it finds it so. */
interface Begun {
  content: string
  name: string
  typed: Record<string, string>
  choices: Record<string, ComposeChoice>
  plan: ComposePreview | undefined
  into: Into
}

/** The project made for an import, once there is one: a second try goes into the same one. */
interface Into {
  made?: { id: string; name: string }
}

export function ComposeImportPage() {
  const { project } = useSearch({ strict: false }) as { project?: string }
  if (useMayAdd(project)) return <Import projectId={project} />
  return (
    <Page width="wide">
      <h1 className="sr-only">Compose File</h1>
      <OnlyLooking project={!!project} />
    </Page>
  )
}

/**
 * A Compose file on the left, and on the right the project it becomes. The file is pasted, chosen,
 * dropped anywhere, or fetched when it is only a link; nothing is created until Import.
 */
function Import({ projectId }: { projectId?: string }) {
  const project = useProject(projectId ?? '')
  const { current: workspace } = useWorkspace()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const narrow = useMediaQuery('(max-width: 47.99rem)')
  const editor = useRef<HTMLTextAreaElement>(null)
  const chooser = useRef<HTMLInputElement>(null)

  const from: LinkProps = projectId ? { to: '/projects/$projectId', params: { projectId } } : { to: '/new' }

  const { history } = useRouter()
  const [visit] = useState(() => history.location.state.__TSR_key)
  // The import belongs to the visit, not to the page: it goes on while one is away, and is still under
  // way for whoever comes back.
  const mutations = qc.getMutationCache()
  const mine = useMemo(() => ({ mutationKey: [IMPORT, visit] }), [visit])
  const [before] = useState((): Partial<Begun> | undefined => {
    const then = mutations.findAll(mine).at(-1)?.state
    // After one that went well the page begins anew.
    if (!then || then.status === 'success') return undefined
    const begun = then.variables as Begun
    // Another file since it failed has only the project in common with it.
    return then.status === 'pending' || begun.content === drafted(visit) ? begun : { into: begun.into }
  })
  const last = useMutationState({ filters: mine, select: ({ state }) => ({ status: state.status, error: state.error }) }).at(-1)
  const importing = last?.status === 'pending'
  /** The failure that was read and closed; the import itself is kept, with the project it made. */
  const [closed, setClosed] = useState<Error | null>()
  const [content, setContent] = useState(() => sessionStorage.getItem(COMPOSE_HANDOFF) ?? drafted(visit))
  /** What a phone shows: of a file that came whole its map, unless it has to be mended. */
  const [view, setView] = useState<'file' | 'map'>(content.trim() ? 'map' : 'file')
  // Taken only once the page stands: React may begin to draw it more than once.
  useEffect(() => sessionStorage.removeItem(COMPOSE_HANDOFF), [])
  useEffect(() => draft(visit, content), [visit, content])
  /** Where the file came from, for the project's name. */
  const [origin, setOrigin] = useState<string>()
  const [typed, setTyped] = useState<Record<string, string>>(before?.typed ?? {})
  const [choices, setChoices] = useState<Record<string, ComposeChoice>>(before?.choices ?? {})
  const [name, setName] = useState(before?.name)
  const [open, setOpen] = useState<string>()
  const [asked, setAsked] = useState(false)

  // ---- reading the file -------------------------------------------------------------------------

  const now = useMemo<ComposeRequest>(() => ({ content, values: typedOnly(typed), choices }), [content, typed, choices])
  const read = (r: ComposeRequest) => ({
    queryKey: keys.composePreview(projectId, r),
    queryFn: () => api.composePreview({ ...r, projectId }),
    retry: false,
    staleTime: Infinity,
  })
  // A link is replaced by the file it leads to.
  const latest = useRef(content)
  const fetchFile = useMutation({
    mutationFn: (url: string) => api.composePreview({ url, projectId }),
    meta: { silent: true },
    onSuccess: (p, url) => {
      if (linkIn(latest.current) !== url) return
      qc.setQueryData(keys.composePreview(projectId, { content: p.content, values: {}, choices: {} }), p)
      replace(p.content, url)
    },
  })
  const link = linkIn(content)

  // Typing is waited for; a file that came in whole, and a choice, are read at once.
  const hurry = useRef(true)
  const [request, setRequest] = useState(now)
  const settle = useEffectEvent(() => {
    setRequest(now)
    if (link && link !== fetchFile.variables) fetchFile.mutate(link)
  })
  useEffect(() => {
    latest.current = now.content ?? ''
    const t = setTimeout(settle, hurry.current ? 0 : 450)
    hurry.current = false
    return () => clearTimeout(t)
  }, [now])
  const preview = useQuery({
    ...read(request),
    enabled: !!request.content?.trim() && !linkIn(request.content),
    // Back from giving a private image its registry, in another tab.
    refetchOnWindowFocus: (q) => (q.state.data?.plan.services.some(missingImage) ? 'always' : false),
  })

  // The last plan that could be read stays on the map while the file is being changed.
  const [plan, setPlan] = useState(before?.plan)
  // While it is imported its services already have their names in the project, and it stays as it was.
  if (preview.data && preview.data !== plan && content.trim() && !importing) setPlan(preview.data)
  if (!content.trim() && plan) setPlan(undefined)

  const came = useRef(false)
  const replace = (text: string, from?: string) => {
    hurry.current = true
    setPlan(undefined)
    setOrigin(from)
    setChoices({})
    setAsked(false)
    setContent(text)
    came.current = true
    if (narrow && text.trim()) setView('map')
  }
  const take = (f: File | undefined) => {
    if (!f) return
    if (f.size > MAX) return void toast.error(`${f.name} is larger than 256 KiB`)
    if (!/\.ya?ml$/i.test(f.name)) return void toast.error(`${f.name} is not a Compose file: choose a .yml or .yaml file`)
    void f.text().then((text) => replace(text))
  }

  const failure = request !== now ? undefined : link ? (fetchFile.variables === link ? fetchFile.error : undefined) : preview.error
  const problem = useMemo<Problem | undefined>(() => {
    if (!failure) return undefined
    return isAway(failure) || isGone(failure) ? { text: whyNot(failure) } : readProblem(errorMessage(failure), content)
  }, [failure, content])
  // Nothing in the file is wrong: a link that did not answer, or Servera itself.
  const elsewhere = failure && !isGone(failure) && (link || !isApiError(failure) || failure.status < 400 || failure.status >= 500)
  const again = elsewhere ? () => (link ? fetchFile.mutate(link) : void preview.refetch()) : undefined
  const reading = link ? fetchFile.isPending : preview.isFetching
  const trouble = !!problem
  const [wasTrouble, setWasTrouble] = useState(trouble)
  if (trouble !== wasTrouble) {
    setWasTrouble(trouble)
    if (trouble) setView('file')
  }

  // The file is all the page asks for, and stays so while it only has a problem; it makes room for
  // the map once there is one, or one is long in coming.
  const [begun, setBegun] = useState(!!content.trim())
  if (!content.trim() ? begun : !begun && plan) setBegun(!begun)
  const awaited = !begun && preview.isFetching
  useEffect(() => {
    if (!awaited) return
    const t = setTimeout(() => setBegun(true), 500)
    return () => clearTimeout(t)
  }, [awaited])

  // The button a file was asked for with leaves as it comes: the keyboard goes on at what the file
  // becomes, or at what is wrong with it.
  const line = problem?.line
  useEffect(() => {
    if (!came.current || !(plan || trouble)) return
    came.current = false
    if (document.activeElement !== document.body) return
    if (!trouble) document.getElementById('plan')?.focus({ preventScroll: true })
    else if (!window.matchMedia('(pointer: coarse)').matches) showLine(editor.current, line ?? 1)
  }, [plan, trouble, line])

  const toLine = (line: number) => {
    setView('file')
    requestAnimationFrame(() => showLine(editor.current, line))
  }
  const current = !problem && (importing || plan === preview.data) ? plan : undefined
  const remarks = useMemo(() => (current ? leftOut(content, current.plan) : []), [current, content])

  const services = plan?.plan.services ?? []
  const variables = useMemo(() => {
    const known = plan?.plan.variables ?? []
    const more = (problem?.needs ?? []).filter((n) => !known.some((v) => v.name === n))
    return [...known, ...more.map((n) => ({ name: n, required: true, usedBy: [] }))]
  }, [plan, problem])
  // The person's choice shows at once; the plan that follows it arrives a moment later.
  const opened = services.find((s) => s.name === open)
  const shown = opened && {
    ...opened,
    managed: choices[opened.name]?.managed ?? opened.managed,
    public: choices[opened.name]?.public ?? opened.public,
  }

  // ---- importing --------------------------------------------------------------------------------

  const called = useMemo(() => (plan ? projectName(plan.content, origin, plan.plan) : ''), [plan, origin])
  const into = useRef<Into>(before?.into ?? {})
  const here = () => history.location.state.__TSR_key === visit
  const run = useMutation({
    ...mine,
    mutationFn: async ({ name: wanted, into }: Begun) => {
      // The file as it is now, planned again: what is wrong with it is said before anything exists.
      const fresh = await qc.fetchQuery(read(now)).catch(() => undefined)
      if (!fresh || unanswered(fresh.plan.variables, typed).length > 0) return undefined
      if (!projectId && !into.made) {
        const { project: p } = await api.createProject({ name: wanted, workspaceId: workspace?.id })
        into.made = { id: p.id, name: wanted }
      } else if (into.made && into.made.name !== wanted) {
        await api.updateProject(into.made.id, { name: wanted })
        into.made.name = wanted
      }
      const id = projectId ?? into.made!.id
      await api.importCompose(id, { content, values: answers(fresh.plan.variables, typed), choices })
      return id
    },
    // The pill says a failure itself, and still does to whoever comes back later.
    meta: { silent: true },
    gcTime: Infinity,
    onError: (err, { into }) => {
      if (!here()) toast.error(`The Compose file was not imported: ${whyNot(err)}`)
      if (!isGone(err)) return
      // One made here is made anew by the next try.
      into.made = undefined
      // Of a given one, reading the file again says so.
      if (projectId) void preview.refetch()
    },
    onSuccess: (id, { into }) => {
      if (!id) return
      sessionStorage.removeItem(DRAFT)
      void qc.invalidateQueries({ queryKey: keys.projects })
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(id) })
      // Under way until the project is there, so that nothing is pressed again.
      return arrive(here(), into.made?.name ?? pluralize(services.length, 'service'), () => navigate({ to: '/projects/$projectId', params: { projectId: id } }))
    },
  })
  // That a given project is gone is said with the file already.
  const failed = last?.error && last.error !== closed && !(projectId && isGone(last.error)) ? whyNot(last.error) : undefined
  const press = () => {
    if (services.length === 0 || importing) return
    if (problem) return
    const first = unanswered(variables, typed)[0]
    if (!first) return run.mutate({ content, name: name?.trim() || called, typed, choices, plan, into: into.current })
    setAsked(true)
    setView('file')
    requestAnimationFrame(() => document.getElementById(`value-${first.name}`)?.focus())
  }

  // ---- the page's own keys ----------------------------------------------------------------------

  useEffect(() => {
    // A finger's keyboard would cover the page before anything was read.
    if (!window.matchMedia('(pointer: coarse)').matches) editor.current?.focus()
  }, [])
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    // Not with a file in hand: it is kept nowhere else.
    if (e.key !== 'Escape' || e.defaultPrevented || content.trim() || (isTypingTarget(e.target) && e.target !== editor.current) || overlayOpen()) return
    void navigate(from)
  })
  // Pasted anywhere, it is the file.
  const onPaste = useEffectEvent((e: ClipboardEvent) => {
    const text = e.clipboardData?.getData('text/plain')
    if (!text?.trim() || isTypingTarget(e.target) || overlayOpen()) return
    e.preventDefault()
    replace(text)
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    window.addEventListener('paste', onPaste)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('paste', onPaste)
    }
  }, [])

  const pill = services.length > 0 && (
    <ImportPill
      project={
        projectId ? (
          <ProjectName>{project.data?.project.name}</ProjectName>
        ) : (
          <label className="-mr-1.5 flex min-w-0 items-center gap-1 text-fg-muted">
            Project
            <input
              value={name ?? called}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && press()}
              placeholder={called}
              autoComplete="off"
              spellCheck={false}
              className="field-sizing-content h-8 max-w-48 min-w-12 rounded-control px-2 pb-0.5 font-medium text-ellipsis text-fg outline-none transition-[background-color,box-shadow] placeholder:text-fg-subtle hover:bg-surface-2 focus:shadow-[inset_0_0_0_1.5px_var(--fg)]"
            />
          </label>
        )
      }
      count={services.length}
      run={{ isPending: importing, error: failed, reset: () => setClosed(last?.error) }}
      onImport={trouble ? undefined : press}
    />
  )

  return (
    <div
      className="relative flex h-full [--file:clamp(340px,38%,560px)]"
      onDrop={(e) => {
        const f = e.dataTransfer.files[0]
        if (!f) return
        e.preventDefault()
        take(f)
      }}
    >
      <h1 className="sr-only">Compose File</h1>
      <BackArrow to={from} className={cn(atEdge, 'transition-opacity', begun && 'pointer-events-none invisible opacity-0')} />
      {/* Under the bar, and like it: what scrolls fades as it comes near. */}
      {begun && (
        <div className="pointer-events-none absolute inset-x-0 top-0 z-10 flex h-16 items-start justify-center bg-linear-to-b from-bg from-70% to-transparent pt-1 animate-fade-in *:pointer-events-auto md:hidden">
          <Segmented
            label="Show"
            value={view}
            onChange={setView}
            options={[
              { value: 'file', label: 'File' },
              { value: 'map', label: 'Map' },
            ]}
          />
        </div>
      )}

      <div
        className={cn(
          'flex flex-col gap-3 md:absolute md:z-1 md:transition-[left,top,width,height] md:duration-[440ms]',
          begun ? 'md:top-6 md:left-4 md:h-[calc(100%-40px)] md:w-(--file)' : 'md:top-[calc(40px+4vh)] md:left-[calc(50%-320px)] md:h-[min(60%,400px)] md:w-[640px]',
          'max-md:min-w-0 max-md:flex-1 max-md:overflow-y-auto max-md:px-4 max-md:pb-(--foot)',
          begun ? 'max-md:pt-16' : 'max-md:pt-2',
          begun && view === 'map' && 'max-md:hidden',
        )}
      >
        <section className="pane flex flex-1 flex-col divide-y divide-border overflow-clip max-md:min-h-[50dvh] max-md:flex-[1_0_auto] md:min-h-0">
          <div className="relative flex flex-1 flex-col max-md:flex-[1_0_auto] md:min-h-0">
            <FileEditor
              ref={editor}
              value={content}
              onChange={(v, whole) => {
                hurry.current = whole
                if (!v.trim() || !content.trim()) setOrigin(undefined)
                if (whole && narrow && !content.trim()) setView('map')
                setContent(v)
              }}
              onLeave={() => document.getElementById(variables.length > 0 ? 'values' : 'plan')?.focus()}
              onSubmit={press}
              problemLine={problem?.line}
            >
              {content === '' && (
                <div className="absolute top-12 left-5 flex flex-wrap gap-2 font-sans">
                  <Button onClick={() => chooser.current?.click()}>Choose File…</Button>
                  <Button variant="ghost" onClick={() => replace(EXAMPLE)}>
                    Try an Example
                  </Button>
                </div>
              )}
            </FileEditor>
            {!begun && link && reading && <MarkLoader label="Reading the file" className="pointer-events-none absolute inset-0 animate-appear" />}
          </div>
          {[...(problem && !narrow ? [problem] : []), ...remarks].map((p) => (
            <Remark key={p.text} on={p} onShow={toLine} onAgain={p === problem ? again : undefined} className={cn('min-h-[52px] w-full shrink-0 px-5 py-3 focus-visible:-outline-offset-2', p === problem ? 'text-danger' : 'text-fg-muted')} />
          ))}
        </section>
        <FileValues
          variables={variables}
          typed={typed}
          onType={(k, v) => setTyped((prev) => ({ ...prev, [k]: v }))}
          onSubmit={press}
          asked={asked}
          className="shrink-0 max-md:order-first md:max-h-[60%] md:overflow-y-auto"
        />
        <input
          ref={chooser}
          type="file"
          accept=".yml,.yaml,application/yaml,text/yaml"
          className="hidden"
          onChange={(e) => {
            take(e.target.files?.[0])
            e.target.value = ''
          }}
        />
      </div>

      {begun && (!narrow || view === 'map') && (
        <section id="plan" aria-label={`What the file becomes${services.length > 0 ? `: ${pluralize(services.length, 'service')}` : ''}`} tabIndex={-1} className="min-h-0 min-w-0 flex-1 animate-fade-in outline-none md:absolute md:inset-y-0 md:right-0 md:left-[calc(var(--file)+16px)]">
          <div className={cn('h-full transition-opacity duration-surface', trouble && 'pointer-events-none opacity-40')} inert={trouble}>
            <PlanMap preview={plan} onOpen={setOpen} />
          </div>
          {reading && !plan && <MarkLoader label="Reading the file" className="pointer-events-none absolute inset-0 animate-appear" />}
          {!narrow && pill}
        </section>
      )}
      {narrow && (problem ? <Remark on={problem} onShow={toLine} onAgain={again} className={cn(changesPill, 'min-h-11 w-max rounded-panel text-danger', !again && 'pr-5')} /> : pill)}

      <PlannedServiceDialog
        service={shown}
        services={services}
        variables={variables}
        typed={typed}
        onChoose={(c) => {
          hurry.current = true
          setChoices((prev) => ({ ...prev, [open!]: { ...prev[open!], ...c } }))
        }}
        onClose={() => setOpen(undefined)}
      />
    </div>
  )
}

/** What is to be said about the file, in one sentence; pressing it leads to the line. */
function Remark({ on, onShow, onAgain, className }: { on: Problem; onShow: (line: number) => void; onAgain?: () => void; className: string }) {
  const look = cn('flex items-center text-left text-body break-words', className)
  const said = (
    <span role="status" className="min-w-0 flex-1">
      {on.text}
    </span>
  )
  if (onAgain) {
    return (
      <div className={cn(look, 'gap-3')}>
        {said}
        <Button size="sm" onClick={onAgain}>
          Try Again
        </Button>
      </div>
    )
  }
  return (
    <button type="button" disabled={!on.line} onClick={() => onShow(on.line!)} className={look}>
      {said}
    </button>
  )
}

const DRAFT = 'servera.compose.draft'

/** The file as it was left, when the page is loaded again or come back to; a new visit begins empty. */
function drafted(visit: string | undefined): string {
  const [of, content] = JSON.parse(sessionStorage.getItem(DRAFT) ?? '[]') as string[]
  return of && of === visit ? content : ''
}

function draft(visit: string | undefined, content: string) {
  if (content && content.length <= MAX) sessionStorage.setItem(DRAFT, JSON.stringify([visit, content]))
  else sessionStorage.removeItem(DRAFT)
}

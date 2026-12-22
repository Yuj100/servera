import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, FilePlus2, Search, Trash2 } from 'lucide-react'
import { LeaveIcon, RenameIcon } from '@/components/ui/acts'
import { lazy, Suspense, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { repoFolder } from '@/lib/deploymentSource'
import { useKept } from '@/lib/kept'
import { isMac, isTypingTarget, overlayOpen, stayInField } from '@/lib/platform'
import { keys, useDeploy, useVariables } from '@/lib/queries'
import type { CodeFile, FunctionCode } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import type { CodeEditorHandle } from './CodeEditor'
import { CodePill } from './CodePill'
import { TheirsDialog } from './TheirsDialog'
import { baseOf, clashesOf, draftOf, entryOf, pathProblem, realEdits, setBase, setDraft, useBase, useDraft, withEdits, type Code, type Edits } from './draft'
import { useFlight } from './flight'
import { TestPanel } from './TestPanel'

// CodeMirror is loaded only when the place opens, so the dashboard's first load does not grow.
const CodeEditor = lazy(() => import('./CodeEditor').then((m) => ({ default: m.CodeEditor })))

/** More names than this stand in a column beside the code, not in a line above it. */
const FEW = 5

/**
 * A function's code (ADR 0067): an editor that fills the page. What is written waits in the pill at
 * the foot until it is deployed; Test sends the function a request, beside its code.
 */
export function CodeTab({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const code = useQuery({ queryKey: keys.functionCode(service.id, envId), queryFn: () => api.functionCode(service.id, envId) })
  const failure = useFailure(code)
  if (failure) return <PageError className="h-full" title="The code could not be read" error={failure} onRetry={() => void code.refetch()} />
  if (!code.data) {
    return (
      <div role="status" aria-label="Loading" className="h-full pt-15">
        <Waiting />
      </div>
    )
  }
  return <Desk key={`${service.id}:${envId}`} ctx={ctx} code={code.data} />
}

function Desk({ ctx, code }: { ctx: ServiceContext; code: FunctionCode }) {
  const { service, config, deployment } = ctx.node
  const envId = ctx.environment.id
  const key = `${service.id}:${envId}`
  const qc = useQueryClient()
  const variables = useVariables(service.id, envId)
  const canDeploy = useCanDeploy(ctx.projectId)
  // A folder of a repository is read here and changed there.
  const mayWrite = canDeploy && !code.repo
  const edits = useDraft(key)
  const files = useMemo(() => withEdits(code.files, edits), [code.files, edits])
  const changed = useMemo(() => Object.keys(realEdits(code.files, edits)), [code.files, edits])
  const entry = entryOf(files)
  const [open, setOpen] = useKept<string | undefined>(`code.open:${key}`, undefined)
  const shown = files.find((f) => f.path === open) ?? files[0]
  const [testing, setTesting] = useKept(`code.test:${key}`, false)
  const [naming, setNaming] = useState<'new' | 'rename' | null>(null)
  const editor = useRef<CodeEditorHandle>(null)
  const testButton = useRef<HTMLButtonElement>(null)
  const flight = useFlight(ctx, changed.length > 0)
  // Only a function that answers requests can be sent one; a cron or a worker runs on its own.
  const answers = canDeploy && !config.deploy.cronSchedule && config.source.mode !== 'worker'

  const names = useMemo(() => {
    const v = variables.data
    // The function's own variables first, then the ones Servera provides.
    return v ? [...new Set([...v.variables.map((x) => x.key).sort(), ...[...(v.provided ?? [])].sort()])] : []
  }, [variables.data])

  // Somebody else may save the code while it is written here. What they changed in other files is simply
  // there; a file both changed is looked at first.
  const base = useBase(key)
  const clashes = useMemo(() => clashesOf(base, code, edits), [base, code, edits])
  const [comparing, setComparing] = useState(false)
  useEffect(() => {
    if (clashes.length === 0 && baseOf(key)?.bundle !== code.bundle) setBase(key, code)
  }, [clashes, code, key])

  const put = (change: Record<string, string | null | undefined>) => {
    const next = { ...draftOf(key), ...change }
    setDraft(key, realEdits(code.files, Object.fromEntries(Object.entries(next).filter((e): e is [string, string | null] => e[1] !== undefined))))
  }

  // What was saved is no edit any more; what was typed in the meantime is, and waits for the next. Only
  // once the saved files are here: without its edits the old text would show, and the cursor be lost.
  useEffect(() => {
    const held = draftOf(key)
    const real = realEdits(code.files, held)
    if (Object.keys(real).length < Object.keys(held).length) setDraft(key, real)
  }, [code.files, key])

  const deploy = useDeploy(ctx.projectId, envId)
  const save = useMutation({
    meta: { silent: true },
    onError: (e) => {
      if (!isApiError(e) || e.status !== 412) toast.error(errorMessage(e))
    },
    mutationFn: async (written: Edits) => {
      for (let now: Code = code; Object.keys(realEdits(now.files, written)).length > 0; ) {
        try {
          const saved = await api.putFunctionCode(service.id, envId, { files: withEdits(now.files, written), base: now.bundle || undefined })
          setBase(key, saved)
          qc.setQueryData(keys.functionCode(service.id, envId), saved)
          break
        } catch (e) {
          if (!isApiError(e) || e.status !== 412) throw e
          // Theirs is newer: these edits go into it, unless both changed a file. Then the pill says so.
          now = await qc.fetchQuery({ queryKey: keys.functionCode(service.id, envId), queryFn: () => api.functionCode(service.id, envId), staleTime: 0 })
          if (clashesOf(baseOf(key), now, written).length > 0) throw e
        }
      }
      await deploy.mutateAsync(service.id)
    },
  })
  const unborn = mayWrite && !deployment && files.length > 0
  const run = () => {
    if (clashes.length > 0) setComparing(true)
    else if (mayWrite && !save.isPending && (changed.length > 0 || unborn)) save.mutate(edits)
  }

  // The keys of an editor work wherever the cursor is, before the browser takes them.
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (overlayOpen() || e.altKey) return
    const mod = isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
    const act =
      mod && !e.shiftKey && e.key === 's'
        ? run
        : mod && !e.shiftKey && e.key === 'f'
          ? () => editor.current?.find()
          : e.key === 'Enter' && e.shiftKey && !mod && changed.length > 0 && !isTypingTarget(e.target)
            ? run
            : undefined
    if (!act) return
    e.preventDefault()
    e.stopPropagation()
    act()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [])

  const discard = () => {
    const dropped = draftOf(key)
    setDraft(key, {})
    editor.current?.focus()
    toast('Changes discarded', { action: { label: 'Put Back', onClick: () => setDraft(key, dropped) } })
  }
  const remove = ({ path, content }: CodeFile) => {
    put({ [path]: null })
    toast(`${path} removed`, { action: { label: 'Put Back', onClick: () => put({ [path]: content }) } })
  }

  const folder = code.repo ? repoFolder(code.repo, code.rootDir, code.commit) : undefined
  const column = files.length > FEW
  const ownFile = mayWrite && shown && shown.path !== entry

  return (
    <div className="relative flex h-full min-h-0">
      <div className={cn('grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] grid-rows-[60px_minmax(0,1fr)] sm:[--code-margin:20px]', column && 'md:grid-cols-[232px_minmax(0,1fr)] md:[--code-margin:0px]')}>
        <FileNames files={files} open={shown?.path} changed={changed} column={column} onOpen={setOpen} />
        <div className="col-start-2 row-start-1 flex min-w-0 items-center gap-2 justify-self-end pr-5 pl-3">
          {folder &&
            (folder.url ? (
              <a href={folder.url} target="_blank" rel="noreferrer noopener" title="A push to the repository changes these files" className="mr-2 truncate text-body text-fg-muted transition-colors hover:text-fg max-md:hidden">
                {folder.label}
              </a>
            ) : (
              <span className="mr-2 truncate text-body text-fg-muted max-md:hidden">{folder.label}</span>
            ))}
          {answers && (deployment || flight.d) && !testing && (
            <Button ref={testButton} onClick={() => setTesting(true)}>
              Test
            </Button>
          )}
          {files.length > 0 && (
            <MenuRoot>
              <MenuTrigger asChild>
                <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
                  <Ellipsis className="size-[18px]" />
                </IconButton>
              </MenuTrigger>
              <MenuContent align="end" onCloseAutoFocus={stayInField}>
                {mayWrite && (
                  <MenuItem icon={<FilePlus2 />} onSelect={() => setNaming('new')}>
                    Add File…
                  </MenuItem>
                )}
                <MenuItem icon={<Search />} onSelect={() => requestAnimationFrame(() => editor.current?.find())}>
                  Search
                </MenuItem>
                {folder?.url && (
                  <MenuItem icon={<LeaveIcon />} onSelect={() => window.open(folder.url, '_blank', 'noopener')}>
                    Open Repository
                  </MenuItem>
                )}
                {ownFile && (
                  <>
                    <MenuItem icon={<RenameIcon />} onSelect={() => setNaming('rename')}>
                      Rename {nameOf(shown.path)}…
                    </MenuItem>
                    <MenuSeparator />
                    <MenuItem icon={<Trash2 />} danger onSelect={() => remove(shown)}>
                      Remove {nameOf(shown.path)}
                    </MenuItem>
                  </>
                )}
              </MenuContent>
            </MenuRoot>
          )}
        </div>
        <div className={cn('col-span-2 row-start-2 min-h-0', column && 'md:col-span-1 md:col-start-2')}>
          {shown ? (
            <Suspense fallback={<Waiting />}>
              <CodeEditor ref={editor} path={shown.path} value={shown.content} onChange={(path, content) => put({ [path]: content })} variables={names} readOnly={!mayWrite} />
            </Suspense>
          ) : (
            <EmptyState
              className="h-full"
              title={code.repo ? 'Its files show here once it is deployed' : 'No files yet'}
              action={
                code.repo
                  ? canDeploy && !flight.d && (
                      <Button variant="primary" loading={deploy.isPending} onClick={() => deploy.mutate(service.id)}>
                        Deploy
                      </Button>
                    )
                  : mayWrite && (
                      <Button variant="primary" onClick={() => setNaming('new')}>
                        Add File
                      </Button>
                    )
              }
            />
          )}
        </div>
      </div>
      {testing && answers && (
        <TestPanel
          ctx={ctx}
          flight={flight}
          edited={changed.length > 0}
          files={files.map((f) => f.path)}
          onPlace={(p) => {
            setOpen(p.path)
            requestAnimationFrame(() => editor.current?.go(p.line, p.column))
          }}
          onClose={() => {
            setTesting(false)
            requestAnimationFrame(() => testButton.current?.focus())
          }}
        />
      )}
      <CodePill ctx={ctx} flight={flight} changed={changed.length} clashes={clashes} onCompare={() => setComparing(true)} unborn={unborn} saving={save.isPending} onDeploy={run} onDiscard={discard} />
      <TheirsDialog
        open={comparing && clashes.length > 0}
        onClose={() => setComparing(false)}
        paths={clashes}
        theirs={code.files}
        mine={files}
        onTheirs={() => {
          put(Object.fromEntries(clashes.map((path) => [path, undefined])))
          setBase(key, code)
          setComparing(false)
        }}
        onMine={() => {
          setBase(key, code)
          setComparing(false)
        }}
      />
      <DialogRoot open={!!naming} onOpenChange={(o) => !o && setNaming(null)}>
        {naming && (
          <DialogContent title={naming === 'new' ? 'Add File' : `Rename ${nameOf(shown.path)}`}>
            <NameForm
              from={naming === 'rename' ? shown.path : undefined}
              taken={files.map((f) => f.path)}
              onCancel={() => setNaming(null)}
              onName={(path) => {
                put(naming === 'rename' ? { [shown.path]: null, [path]: shown.content } : { [path]: '' })
                setOpen(path)
                setNaming(null)
              }}
            />
          </DialogContent>
        )}
      </DialogRoot>
    </div>
  )
}

const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const folderOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf('/')))

/** The files: one is a name, a few stand in a line, many in a column by their folders. */
function FileNames({ files, open, changed, column, onOpen }: { files: CodeFile[]; open: string | undefined; changed: string[]; column: boolean; onOpen: (path: string) => void }) {
  const list = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    list.current?.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [open])
  if (files.length < 2) return <h2 className="self-center truncate pl-5 text-body font-medium sm:pl-15">{files[0]?.path}</h2>
  const folders = new Map<string, CodeFile[]>()
  for (const f of files) folders.set(folderOf(f.path), [...(folders.get(folderOf(f.path)) ?? []), f])
  return (
    <nav
      ref={list}
      aria-label="Files"
      className={cn(
        'fade-more col-start-1 row-start-1 flex min-w-0 items-center gap-0.5 overflow-x-auto overscroll-x-contain pr-3 pl-1.5 [scrollbar-width:none] sm:pl-[46px]',
        column && 'md:row-span-2 md:flex-col md:items-stretch md:overflow-y-auto md:pt-3 md:pb-(--foot) md:pl-5',
      )}
    >
      {[...folders.keys()].sort().map((folder) => (
        <div key={folder} role="group" aria-label={folder || undefined} className={cn('contents', column && 'md:flex md:shrink-0 md:flex-col md:gap-0.5 md:not-last:pb-4')}>
          {column && folder && <h3 className="truncate px-3.5 pb-1 text-caption text-fg-subtle max-md:hidden">{folder}</h3>}
          {folders.get(folder)!.map(({ path }) => (
            <button
              key={path}
              type="button"
              title={path}
              aria-current={path === open ? 'true' : undefined}
              onClick={() => onOpen(path)}
              className={cn(
                // The open one stands clear of the fade at the edge.
                'flex h-9 max-w-72 shrink-0 scroll-mx-12 items-center gap-2 rounded-full px-3.5 text-body font-medium transition-colors',
                column && 'md:max-w-none md:scroll-my-6',
                path === open ? 'bg-surface-2 text-fg' : 'text-fg-muted hover:text-fg',
              )}
            >
              <span className="flex min-w-0">
                {folder && <span className={cn('truncate font-normal text-fg-subtle', column && 'md:hidden')}>{folder}/</span>}
                <span className={cn('truncate', folder && 'max-w-[85%] shrink-0', column && 'md:max-w-none md:shrink')}>{nameOf(path)}</span>
              </span>
              {changed.includes(path) && <span role="img" aria-label="Changed" className={cn('size-2 shrink-0 rounded-full bg-change', column && 'md:ml-auto')} />}
            </button>
          ))}
        </div>
      ))}
    </nav>
  )
}

/** The shape of code, where the code will stand. */
function Waiting() {
  return (
    <div className="flex animate-appear flex-col pt-1 pl-5 sm:pl-15">
      {['w-56', 'w-24', 'ml-4 w-72', 'ml-8 w-48', 'ml-8 w-80', 'ml-12 w-64', 'ml-8 w-10', 'ml-8 w-56', 'ml-4 w-10', 'w-6'].map((w, i) => (
        <span key={i} className="flex h-[21.45px] items-center">
          <Skeleton className={cn('h-2.5', w)} />
        </span>
      ))}
    </div>
  )
}

function NameForm({ from, taken, onName, onCancel }: { from?: string; taken: string[]; onName: (path: string) => void; onCancel: () => void }) {
  const [text, setText] = useState(from ?? '')
  const path = text.trim().replace(/^\.?\/+/, '')
  const problem = path && path !== from ? pathProblem(path, taken.filter((t) => t !== from)) : ''
  // While a name is being typed it may end with the / of its folder.
  const typing = path.endsWith('/') && !pathProblem(path.slice(0, -1), [])
  const go = (e: FormEvent) => {
    e.preventDefault()
    if (path && path !== from && !problem) onName(path)
  }
  return (
    <form onSubmit={go} className="flex flex-col gap-5">
      <Field label="Name" htmlFor="file-name" error={typing ? undefined : problem}>
        <Input id="file-name" autoFocus value={text} onChange={(e) => setText(e.target.value)} aria-invalid={!!problem && !typing} placeholder="lib/db.ts" autoCapitalize="off" autoCorrect="off" spellCheck={false} className="font-mono" />
      </Field>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!path || path === from || !!problem}>
          {from ? 'Rename' : 'Add File'}
        </Button>
      </DialogFooter>
    </form>
  )
}

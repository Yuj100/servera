import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FilePlus2, FlaskConical, X } from 'lucide-react'
import { lazy, Suspense, useMemo, useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { Spinner } from '@/components/ui/Spinner'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { modKey } from '@/lib/platform'
import { keys, useVariables } from '@/lib/queries'
import type { CodeFile } from '@/lib/types'
import type { ServiceContext } from '../service/ServicePage'
import { TestPanel } from './TestPanel'

// CodeMirror is loaded only when the tab opens, so the dashboard's first load does not grow.
const CodeEditor = lazy(() => import('./CodeEditor').then((m) => ({ default: m.CodeEditor })))

const ENTRIES = ['index.ts', 'index.tsx', 'index.js', 'index.mjs', 'main.ts', 'main.js', 'main.py', 'main.go', 'index.php']
const RUNTIME_NAMES: Record<string, string> = { bun: 'Bun', node: 'Node', python: 'Python', deno: 'Deno', go: 'Go', php: 'PHP' }

/**
 * A function's code (ADR 0067): its files, edited here and deployed with ⌘S. Saving writes them as
 * the environment's config and deploys the function at once; what has not been deployed yet is
 * marked on its file.
 */
export function CodeTab({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const code = useQuery({ queryKey: keys.functionCode(service.id, envId), queryFn: () => api.functionCode(service.id, envId) })
  const variables = useVariables(service.id, envId)
  // Edits not saved yet, by path; a removed file is null.
  const [edits, setEdits] = useState<Record<string, string | null>>({})
  const [added, setAdded] = useState<string[]>([])
  const [open, setOpen] = useState<string>()
  const [adding, setAdding] = useState(false)
  const [testing, setTesting] = useState(false)
  const cfg = ctx.node.config
  // Only a function that answers HTTP can be sent a request; a cron or worker runs on its own.
  const answers = !cfg.deploy.cronSchedule && cfg.source.mode !== 'worker'
  const running = ctx.node.deployment?.status === 'active'

  const saved = useMemo(() => code.data?.files ?? [], [code.data])
  // A folder of a repository: read here, changed there (ADR 0067).
  const fromRepo = !!code.data?.repo
  const files: CodeFile[] = useMemo(() => {
    const out = saved.filter((f) => edits[f.path] !== null).map((f) => ({ path: f.path, content: edits[f.path] ?? f.content }))
    for (const p of added) if (edits[p] != null && !out.some((f) => f.path === p)) out.push({ path: p, content: edits[p] ?? '' })
    return out
  }, [saved, edits, added])
  const changed = (p: string) => {
    const before = saved.find((f) => f.path === p)
    return edits[p] !== undefined && edits[p] !== before?.content
  }
  const dirty = files.some((f) => changed(f.path)) || saved.some((f) => edits[f.path] === null)
  const entry = files.find((f) => ENTRIES.includes(f.path))?.path
  const shown = files.find((f) => f.path === open)?.path ?? entry ?? files[0]?.path

  const names = useMemo(() => {
    const v = variables.data
    // The function's own variables first, then the ones Servera provides.
    return v ? [...new Set([...v.variables.map((x) => x.key).sort(), ...[...v.provided].sort()])] : []
  }, [variables.data])

  const deploy = useMutation({
    mutationFn: async () => {
      const saved = await api.putFunctionCode(service.id, envId, { files })
      // The saved files are what the editor shows next, before the edits that made them go.
      qc.setQueryData(keys.functionCode(service.id, envId), saved)
      await api.deploy(service.id, envId)
    },
    onSuccess: () => {
      setEdits({})
      setAdded([])
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(ctx.projectId) })
      toast.success(`Deploying ${service.name}`)
    },
  })
  const save = () => {
    if (!fromRepo && !deploy.isPending && (dirty || !ctx.node.deployment)) deploy.mutate()
  }

  if (code.isPending) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (code.isError) return <ErrorState message={errorMessage(code.error)} onRetry={() => void code.refetch()} />

  const remove = (p: string) => {
    setEdits((e) => ({ ...e, [p]: null }))
    setAdded((a) => a.filter((x) => x !== p))
    if (open === p) setOpen(undefined)
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex items-center gap-2 border-b border-border pr-3 pl-2 sm:pr-5">
        {/* The files, as tabs: the open one underlined; what is not deployed marked with a dot. */}
        <div className="flex min-w-0 flex-1 items-center overflow-x-auto" role="tablist" aria-label="Files">
          {files.map((f) => (
            <div key={f.path} className="group relative flex shrink-0 items-center">
              <button
                type="button"
                role="tab"
                aria-selected={f.path === shown}
                onClick={() => setOpen(f.path)}
                className={cn(
                  'flex h-10 items-center gap-1.5 px-3 font-mono text-caption transition-colors',
                  f.path === shown ? 'text-fg shadow-[inset_0_-2px_0_var(--fg)]' : 'text-fg-muted hover:text-fg',
                )}
              >
                {f.path}
                {changed(f.path) && <span aria-label="Not deployed" className="size-1.5 rounded-full bg-change" />}
              </button>
              {f.path !== entry && !fromRepo && (
                <button
                  type="button"
                  aria-label={`Remove ${f.path}`}
                  onClick={() => remove(f.path)}
                  className="-ml-2 mr-1 hidden size-5 items-center justify-center rounded-xs text-fg-subtle hover:bg-surface-3 hover:text-fg group-hover:flex"
                >
                  <X className="size-3" />
                </button>
              )}
            </div>
          ))}
          {!fromRepo && (
            <IconButton size="sm" label="Add a file" onClick={() => setAdding(true)} className="ml-1 shrink-0">
              <FilePlus2 className="size-3.5" />
            </IconButton>
          )}
        </div>
        {answers && (
          <Button size="sm" variant="ghost" icon={<FlaskConical className="size-3.5" />} aria-pressed={testing} onClick={() => setTesting((v) => !v)}>
            Test
          </Button>
        )}
        <span className="hidden shrink-0 text-caption text-fg-subtle sm:inline">
          {RUNTIME_NAMES[code.data.runtime] ?? code.data.runtime} {code.data.runtimeVersion.replace(/-\d+$/, '')}
        </span>
        {fromRepo ? (
          <span className="hidden min-w-0 shrink truncate text-caption text-fg-muted sm:inline" title="Change the files in the repository: a push deploys them.">
            {code.data.repo}
            {code.data.rootDir ? `/${code.data.rootDir}` : ''}
            {code.data.commit ? ` · ${code.data.commit.slice(0, 7)}` : ''}
          </span>
        ) : (
          <Tooltip content={`Save and deploy · ${modKey}S`}>
            <span>
              <Button size="sm" variant="primary" loading={deploy.isPending} disabled={!dirty && !!ctx.node.deployment} onClick={save}>
                Deploy
              </Button>
            </span>
          </Tooltip>
        )}
      </div>
      <div className={cn('min-h-0 flex-1 bg-bg-subtle', testing && answers && 'border-b border-border')}>
        {shown ? (
          <Suspense
            fallback={
              <div className="flex h-full items-center justify-center">
                <Spinner />
              </div>
            }
          >
            <CodeEditor
              path={shown}
              value={files.find((f) => f.path === shown)?.content ?? ''}
              onChange={(p, v) => setEdits((e) => ({ ...e, [p]: v }))}
              onSave={save}
              variables={names}
              readOnly={fromRepo}
            />
          </Suspense>
        ) : (
          <p className="p-6 text-body text-fg-muted">{fromRepo ? 'Its files show here once it deploys.' : 'No files yet.'}</p>
        )}
      </div>
      {testing && answers && (
        <div className="h-[clamp(200px,34%,360px)] shrink-0">
          <TestPanel serviceId={service.id} environmentId={envId} running={running} />
        </div>
      )}
      <DialogRoot open={adding} onOpenChange={setAdding}>
        {adding && (
          <DialogContent title="Add a file">
            <AddFileForm
              taken={files.map((f) => f.path)}
              onCancel={() => setAdding(false)}
              onAdd={(p) => {
                setEdits((e) => ({ ...e, [p]: '' }))
                setAdded((a) => [...a, p])
                setOpen(p)
                setAdding(false)
              }}
            />
          </DialogContent>
        )}
      </DialogRoot>
    </div>
  )
}

function AddFileForm({ taken, onAdd, onCancel }: { taken: string[]; onAdd: (path: string) => void; onCancel: () => void }) {
  const [path, setPath] = useState('')
  const p = path.trim().replace(/^\.?\/+/, '')
  const problem = !p
    ? ''
    : taken.some((t) => t.toLowerCase() === p.toLowerCase())
      ? 'There is a file with this name.'
      : !/^[A-Za-z0-9_][A-Za-z0-9._-]*(\/[A-Za-z0-9_][A-Za-z0-9._-]*){0,3}$/.test(p)
        ? 'Letters, digits, . _ and -, with / between folders.'
        : ''
  const go = (e: FormEvent) => {
    e.preventDefault()
    if (p && !problem) onAdd(p)
  }
  return (
    <form onSubmit={go} className="flex flex-col gap-5">
      <Field label="Path" htmlFor="fn-path" error={problem}>
        <Input id="fn-path" autoFocus value={path} onChange={(e) => setPath(e.target.value)} placeholder="lib/db.ts" className="font-mono" />
      </Field>
      <DialogFooter>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" disabled={!p || !!problem}>
          Add File
        </Button>
      </DialogFooter>
    </form>
  )
}

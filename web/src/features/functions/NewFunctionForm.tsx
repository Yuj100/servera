import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Braces, Clock, Rocket } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { functionRuntimesQuery } from '@/lib/queries'
import type { CreateServiceInput } from '@/lib/types'
import { RepoPicker } from '@/components/RepoPicker'

/** What each runtime is, in a line: its language and where its packages come from. */
const RUNTIME_TEXT: Record<string, string> = {
  bun: 'TypeScript, packages by import',
  node: 'TypeScript, package.json',
  python: 'Python, requirements.txt',
  deno: 'TypeScript, npm: and jsr: imports',
  go: 'Handle(w, r), go.mod',
  php: 'index.php, composer.json',
}

type Starter = 'http' | 'webhook' | 'cron'

/**
 * A new function (ADR 0067): its runtime and what it starts as. It is made from the runtime's
 * starter files and deployed at once; its Code tab opens next.
 */
export function NewFunctionForm({
  pending,
  error,
  onBack,
  onSubmit,
}: {
  pending: boolean
  error: string | null
  onBack: () => void
  onSubmit: (input: CreateServiceInput) => void
}) {
  const runtimes = useQuery(functionRuntimesQuery)
  const [runtime, setRuntime] = useState('bun')
  const [starter, setStarter] = useState<Starter>('http')
  const [name, setName] = useState('')
  // Its files: written here from a starter, or a folder of a repository, deployed on every push.
  const [from, setFrom] = useState<'here' | 'repo'>('here')
  const [repo, setRepo] = useState('')
  const [branch, setBranch] = useState('')
  const [folder, setFolder] = useState('')
  const rt = runtimes.data?.find((r) => r.key === runtime)
  const ready = !!rt && (from === 'here' || repo.trim() !== '')

  return (
    <form
      className="flex flex-col"
      onSubmit={(e) => {
        e.preventDefault()
        if (!rt || !ready) return
        if (from === 'repo') {
          onSubmit({
            name: name.trim() || undefined,
            source: { type: 'code', runtime: rt.key, repo: repo.trim(), branch: branch || undefined, rootDir: folder.trim().replace(/^\/+|\/+$/g, '') || undefined, autoDeploy: true },
          })
          return
        }
        onSubmit({ name: name.trim() || undefined, source: { type: 'code', runtime: rt.key, autoDeploy: false }, starter })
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
          <Braces className="size-4" />A function
        </span>
      </div>
      <div className="flex flex-col gap-5 p-4">
        {runtimes.isPending ? (
          <SkeletonRows rows={2} />
        ) : runtimes.isError ? (
          <ErrorState message={errorMessage(runtimes.error)} onRetry={() => void runtimes.refetch()} />
        ) : (
          <>
            <div className="grid gap-2.5 sm:grid-cols-3" role="radiogroup" aria-label="Runtime">
              {runtimes.data.map((r) => (
                <Choice
                  key={r.key}
                  on={r.key === runtime}
                  onSelect={() => setRuntime(r.key)}
                  title={`${r.name} ${r.version.replace(/-\d+$/, '')}`}
                  text={RUNTIME_TEXT[r.key] ?? ''}
                />
              ))}
            </div>
            <div className="flex flex-col gap-2">
              <span className="text-body font-medium">Files</span>
              <span className="flex w-fit rounded-control bg-surface-2 p-0.5" role="radiogroup" aria-label="Files">
                {(
                  [
                    ['here', 'Written here'],
                    ['repo', 'From a repository'],
                  ] as const
                ).map(([k, label]) => (
                  <button
                    key={k}
                    type="button"
                    role="radio"
                    aria-checked={from === k}
                    onClick={() => setFrom(k)}
                    className={cn('h-7 rounded-xs px-3 text-caption font-medium', from === k ? 'bg-surface text-fg shadow-raised' : 'text-fg-muted hover:text-fg')}
                  >
                    {label}
                  </button>
                ))}
              </span>
            </div>
            {from === 'repo' && (
              <div className="grid gap-4 sm:grid-cols-[1fr_200px]">
                <Field label="Repository" htmlFor="fn-repo" hint="Each push to its branch deploys the folder again.">
                  <RepoPicker
                    id="fn-repo"
                    value={repo}
                    onChange={(r, b) => {
                      setRepo(r)
                      setBranch(b ?? '')
                    }}
                  />
                </Field>
                <Field label="Folder" htmlFor="fn-folder">
                  <Input id="fn-folder" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="functions/hello" className="font-mono" />
                </Field>
              </div>
            )}
            {from === 'here' && (
            <div className="flex flex-col gap-2">
              <span className="text-body font-medium">Starts as</span>
              <span className="flex w-fit rounded-control bg-surface-2 p-0.5" role="radiogroup" aria-label="Starts as">
                {(rt?.starters ?? []).map((s) => (
                  <button
                    key={s.key}
                    type="button"
                    role="radio"
                    aria-checked={starter === s.key}
                    onClick={() => setStarter(s.key)}
                    className={cn(
                      'h-7 rounded-xs px-3 text-caption font-medium',
                      starter === s.key ? 'bg-surface text-fg shadow-raised' : 'text-fg-muted hover:text-fg',
                    )}
                  >
                    {s.name}
                  </button>
                ))}
              </span>
            </div>
            )}
          </>
        )}
        <Field label="Service name" htmlFor="fn-name" hint="Optional.">
          <Input id="fn-name" maxLength={64} value={name} onChange={(e) => setName(e.target.value)} placeholder="function" />
        </Field>
        {error && <ErrorState message={error} />}
      </div>
      <div className="flex items-center justify-between border-t border-border px-4 py-3">
        <span className="flex items-center gap-1.5 text-xs text-fg-subtle">
          {from === 'here' && starter === 'cron' ? (
            <>
              <Clock className="size-3.5" aria-hidden /> Runs every hour; change it in Settings.
            </>
          ) : (
            <>
              <Rocket className="size-3.5" aria-hidden /> Deploys to the current environment right away.
            </>
          )}
        </span>
        <Button type="submit" variant="primary" loading={pending} disabled={!ready}>
          Create and Deploy
        </Button>
      </div>
    </form>
  )
}

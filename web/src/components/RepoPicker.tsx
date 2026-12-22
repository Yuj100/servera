import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { Check, ChevronDown, GitBranch, Loader2, Lock, RefreshCw } from 'lucide-react'
import { useMemo, useState, type ComponentProps, type KeyboardEvent, type ReactNode } from 'react'
import { GitProviderMark } from '@/components/GitProviderMark'
import { FieldButton } from '@/components/ui/FieldButton'
import { Input } from '@/components/ui/Input'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { isRepoRef, repoLabel, repoName, repoProvider, repoSource } from '@/lib/github'
import { paletteFilter } from '@/lib/paletteFilter'
import { keys } from '@/lib/queries'
import { useGitHubRepos, useWorkspace } from '@/lib/workspace'

// Every place that picks a repository picks it here: the same list, search, loading rows and
// messages, whether it opens from a field (RepoPicker), fills a dialog (RepoList) or a palette of its
// own (RepoOptions).

const rowClass =
  'flex h-10 cursor-pointer items-center gap-3 rounded-control px-2.5 text-lead text-fg-muted outline-none select-none data-[selected=true]:bg-surface-2 data-[selected=true]:text-fg'

const fieldClass =
  'flex h-11 w-full items-center gap-3 rounded-card bg-[var(--field)] px-3.5 text-left shadow-[inset_0_0_0_1px_var(--border-strong)] outline-none hover:shadow-[inset_0_0_0_1px_var(--fg-subtle)] focus-visible:shadow-[inset_0_0_0_1px_var(--fg-subtle),0_0_0_4px_var(--accent-soft)] data-[state=open]:shadow-[inset_0_0_0_1px_var(--fg-subtle)]'

const searchClass = 'h-12 w-full border-b border-border bg-transparent px-4 text-lead outline-none placeholder:text-fg-subtle'

// A key pressed in a picker stays in it: its list is portalled, and React would otherwise carry
// the key to the form around the field (a palette goes back on Backspace in an empty field).
const keep = (e: KeyboardEvent) => e.stopPropagation()

const same = (a: string, b: string) => repoName(a).toLowerCase() === repoName(b).toLowerCase()

/**
 * The repositories of the GitHub accounts and Git servers the workspace may use (ADR 0042, 0044),
 * newest activity first, as items of a cmdk list. What is typed, when it names a repository the
 * list lacks (a public one, or one on a server not connected), is offered first as it is.
 */
export function RepoOptions({
  query,
  value,
  verb = 'Use',
  busy,
  onPick,
}: {
  query: string
  /** The repository chosen now, checked in the list. */
  value?: string
  /** What picking the typed repository does: "Use", "Deploy". */
  verb?: string
  /** The repository whose pick is under way, with a spinner. */
  busy?: string
  onPick: (repo: string, defaultBranch?: string) => void
}) {
  const repos = useGitHubRepos()
  const list = useMemo(() => [...(repos.data ?? [])].sort((a, b) => b.pushedAt.localeCompare(a.pushedAt)), [repos.data])
  const typed = repoName(query)
  const custom = isRepoRef(typed) && !list.some((r) => same(repoSource(r), typed))
  const trailing = (repo: string, rest?: ReactNode) =>
    busy !== undefined && same(busy, repo) ? <Loader2 className="size-4 shrink-0 animate-spin" /> : rest
  return (
    <>
      {custom && (
        // Matched by what was typed, so a pasted address finds it too; a visible item, unlike a
        // force-mounted one, keeps the list's "no match" away and stays first.
        <Command.Item value={`custom ${typed}`} keywords={[query]} onSelect={() => onPick(typed)} className={rowClass}>
          <GitProviderMark provider={repoProvider(typed)} className="size-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate">
            {verb} <span className="font-medium text-fg">{repoLabel(typed)}</span>
          </span>
          {trailing(typed)}
        </Command.Item>
      )}
      {repos.isPending ? (
        <RepoSkeleton />
      ) : repos.isError && !repos.data ? (
        // Never listed. A refresh that fails keeps the list it had.
        <p className="px-2.5 py-3 text-caption leading-relaxed text-fg-muted">
          <Link to="/settings/$pane" params={{ pane: 'sources' }} className="font-medium text-fg underline-offset-2 hover:underline">
            Connect GitHub, GitLab, Gitea or Forgejo
          </Link>{' '}
          to list your repositories, or paste a public one's address.
        </p>
      ) : (
        <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">
          {list.length === 0 ? 'Your Git accounts have no repositories yet.' : 'No repository matches. Paste its address.'}
        </Command.Empty>
      )}
      {list.map((r) => {
        const src = repoSource(r)
        return (
          <Command.Item
            key={src}
            value={`${r.fullName} ${r.connection ?? ''} ${src}`}
            onSelect={() => onPick(src, r.defaultBranch)}
            className={rowClass}
          >
            <GitProviderMark provider={r.provider} className="size-4 shrink-0" />
            <span className="min-w-0 flex-1 truncate">{r.fullName}</span>
            {trailing(
              src,
              <span className="flex shrink-0 items-center gap-2 text-caption text-fg-subtle">
                {r.private && <Lock className="size-3.5" aria-label="Private" />}
                {relativeTime(r.pushedAt)}
                {value !== undefined && <Check className={cn('size-4 text-fg', !same(src, value) && 'invisible')} aria-hidden />}
              </span>,
            )}
          </Command.Item>
        )
      })}
    </>
  )
}

/** Rows shaped like the repositories they stand for, while the list loads. */
function RepoSkeleton() {
  return (
    <div role="status" aria-label="Loading repositories">
      {['w-40', 'w-28', 'w-48', 'w-32', 'w-36'].map((w) => (
        <div key={w} className="flex h-10 items-center gap-3 px-2.5">
          <Skeleton className="size-4 rounded-full" />
          <Skeleton className={cn('h-3', w)} />
          <Skeleton className="ml-auto h-2.5 w-12" />
        </div>
      ))}
    </div>
  )
}

/** Below a repository list: where Git servers are connected, and a fresh look at their repositories. */
export function RepoFooter({ dialog }: { dialog?: boolean }) {
  const repos = useGitHubRepos()
  return (
    <div className={cn('flex h-10 items-center justify-between text-caption text-fg-muted', dialog ? 'mt-2 -mb-2' : 'border-t border-border px-4')}>
      <Link to="/settings/$pane" params={{ pane: 'sources' }} className="transition-colors hover:text-fg">
        Git servers
      </Link>
      <button type="button" onClick={() => void repos.refetch()} className="inline-flex items-center gap-1.5 transition-colors hover:text-fg">
        <RefreshCw className={cn('size-3.5', repos.isFetching && 'animate-spin')} aria-hidden />
        Refresh
      </button>
    </div>
  )
}

/** The list with its search, for a popover, or a dialog that asks for nothing else. */
export function RepoList({ dialog, ...options }: { dialog?: boolean } & Pick<ComponentProps<typeof RepoOptions>, 'value' | 'busy' | 'onPick'>) {
  const [q, setQ] = useState('')
  const search = { autoFocus: true, value: q, onValueChange: setQ, placeholder: "Search, or paste a repository's address" }
  return (
    <Command filter={paletteFilter} label="Repositories" loop onKeyDown={keep}>
      {dialog ? (
        <Command.Input {...search} asChild>
          <Input />
        </Command.Input>
      ) : (
        <Command.Input {...search} className={searchClass} />
      )}
      {/* In a dialog it keeps its height, whatever is found. */}
      <Command.List className={cn('overflow-y-auto', dialog ? '-mx-2.5 mt-3 h-80' : 'max-h-80 p-1.5')}>
        <RepoOptions query={q} {...options} />
      </Command.List>
      <RepoFooter dialog={dialog} />
    </Command>
  )
}

/** A field that opens the repository list, searched as you type. */
export function RepoPicker({
  id,
  value,
  onChange,
  defaultOpen = false,
  trigger,
}: {
  id?: string
  value: string
  onChange: (repo: string, defaultBranch?: string) => void
  /** Open at once, for a form whose first question is the repository. */
  defaultOpen?: boolean
  /** What opens the list, where that is not a form's field: a FieldButton. */
  trigger?: ReactNode
}) {
  const [open, setOpen] = useState(defaultOpen)
  const repos = useGitHubRepos()
  const current = repos.data?.find((r) => same(repoSource(r), value))
  const pick = (repo: string, branch?: string) => {
    onChange(repo, branch)
    setOpen(false)
  }
  return (
    <PopoverRoot open={open} onOpenChange={setOpen}>
      {trigger ? (
        <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      ) : (
        <PopoverTrigger id={id} aria-label="Repository" className={fieldClass}>
          <GitProviderMark provider={current?.provider ?? repoProvider(value)} className={cn('size-5 shrink-0', !value && 'text-fg-subtle')} />
          <span className={cn('min-w-0 flex-1 truncate text-lead', !value && 'text-fg-subtle')}>{value ? repoLabel(value) : 'Choose a repository'}</span>
          {current?.private && <Lock className="size-3.5 shrink-0 text-fg-subtle" aria-label="Private" />}
          <ChevronDown className="size-4 shrink-0 text-fg-subtle" />
        </PopoverTrigger>
      )}
      <PopoverContent className="w-[var(--radix-popover-trigger-width)] min-w-80 sm:min-w-104">
        <RepoList value={value} onPick={pick} />
      </PopoverContent>
    </PopoverRoot>
  )
}

/**
 * The repository's branches, read from its Git server, the default one first and marked. A branch
 * is never typed: until the repository is chosen there is nothing to pick, and when its branches
 * cannot be read (no access, no network) it builds the default branch, or the one already set.
 * `field` looks like the other fields of a form; `inline` like those of a settings row.
 */
export function BranchPicker({
  id,
  repo,
  value,
  onChange,
  variant = 'inline',
}: {
  id?: string
  repo: string
  value: string
  onChange: (branch: string) => void
  variant?: 'field' | 'inline'
}) {
  const [open, setOpen] = useState(false)
  const name = repoName(repo)
  const { current } = useWorkspace()
  const branches = useQuery({
    queryKey: keys.githubBranches(name, current?.id ?? ''),
    queryFn: () => api.githubBranches(name, current?.id as string),
    enabled: isRepoRef(name) && !!current,
    staleTime: 60_000,
    retry: false,
  })
  const field = variant === 'field'
  const icon = <GitBranch className="size-4 shrink-0 text-fg-subtle" aria-hidden />
  const formClass = cn(fieldClass, 'disabled:cursor-default disabled:hover:shadow-[inset_0_0_0_1px_var(--border-strong)]')
  if (!isRepoRef(name) || branches.isError) {
    const text = value || (isRepoRef(name) ? 'Default branch' : 'Choose a repository first')
    return (
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        {field ? (
          <button type="button" id={id} aria-label="Branch" disabled className={formClass}>
            {icon}
            <span className={cn('min-w-0 flex-1 truncate text-lead', value ? 'font-mono' : 'text-fg-subtle')}>{text}</span>
          </button>
        ) : (
          <FieldButton id={id} aria-label="Branch" disabled noChevron empty={!value}>
            {value ? <span className="font-mono">{text}</span> : text}
          </FieldButton>
        )}
        {branches.isError && <p className="text-caption text-fg-muted">Its branches could not be read: {errorMessage(branches.error)}</p>}
      </div>
    )
  }
  const def = branches.data?.defaultBranch
  const shown = value || def || ''
  const list = branches.data?.branches ?? []
  const sorted = def ? [def, ...list.filter((b) => b !== def)] : list
  return (
    <PopoverRoot open={open} onOpenChange={setOpen}>
      {field ? (
        <PopoverTrigger id={id} aria-label="Branch" disabled={branches.isPending} className={formClass}>
          {icon}
          {branches.isPending ? (
            <Skeleton className="h-3 w-24" />
          ) : (
            <span className={cn('min-w-0 flex-1 truncate font-mono text-lead', !shown && 'text-fg-subtle')}>{shown || 'Choose a branch'}</span>
          )}
          <ChevronDown className="ml-auto size-4 shrink-0 text-fg-subtle" />
        </PopoverTrigger>
      ) : (
        <PopoverTrigger asChild>
          <FieldButton id={id} aria-label={`Branch: ${shown}`} disabled={branches.isPending && !value} empty={!shown}>
            {shown ? <span className="font-mono">{shown}</span> : branches.isPending ? null : 'Choose a branch'}
          </FieldButton>
        </PopoverTrigger>
      )}
      <PopoverContent className="w-[var(--radix-popover-trigger-width)] min-w-64">
        <Command filter={paletteFilter} label="Branches" loop onKeyDown={keep}>
          <Command.Input autoFocus placeholder="Find a branch" className={searchClass} />
          <Command.List className="max-h-80 overflow-y-auto p-1.5">
            <Command.Empty className="px-3 py-6 text-center text-body text-fg-muted">{branches.isPending ? 'Reading its branches…' : 'No branch matches'}</Command.Empty>
            {sorted.map((b) => (
              <Command.Item
                key={b}
                value={b}
                onSelect={() => {
                  onChange(b)
                  setOpen(false)
                }}
                className={rowClass}
              >
                <GitBranch className="size-4 shrink-0" aria-hidden />
                <span className="min-w-0 flex-1 truncate font-mono text-body">{b}</span>
                {b === def && <span className="shrink-0 text-caption text-fg-subtle">default</span>}
                <Check className={cn('size-4 shrink-0 text-fg', b !== shown && 'invisible')} aria-hidden />
              </Command.Item>
            ))}
          </Command.List>
        </Command>
      </PopoverContent>
    </PopoverRoot>
  )
}

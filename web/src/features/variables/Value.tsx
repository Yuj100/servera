import { LockKeyhole } from 'lucide-react'
import type { ReactNode } from 'react'
import { Code } from '@/components/code/Code'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'
import { missing, scopeService, splitReferences, type Reference } from '@/lib/references'
import type { References, Variable } from '@/lib/types'
import { Followed, Name } from './Line'
import { hushed, veiled, type VariableList } from './model'
import { ReferenceMark } from './ReferenceMark'

/**
 * A value as the list shows it: behind dots, or where it leads. A reference is no secret, so it is
 * never hidden; resting on it tells what it leads to.
 */
export function Value({ v, list, refs, selfId, shown }: { v: Variable; list: VariableList; refs: References | undefined; selfId?: string; shown: boolean }) {
  if (v.sealed) return <Sealed />
  if (v.value === '') return <Word>Empty</Word>
  const parts = splitReferences(v.value)
  const resolved = list.resolved[v.key]
  const broken = !!refs && parts.some((p) => p.ref && missing(refs, selfId, p.ref))
  if (!parts.some((p) => p.ref)) return shown ? <Plain>{v.value}</Plain> : <Dots />
  if (shown && resolved !== undefined && !broken) {
    // What it is now; the mark still says that it comes from elsewhere.
    return (
      <span className="flex gap-1.5">
        {parts.length === 1 && <Mark r={parts[0].ref!} refs={refs} selfId={selfId} className="mt-px" />}
        {resolved === '' ? <Word>Empty</Word> : <Plain followed>{resolved}</Plain>}
      </span>
    )
  }
  const texts = parts.map((p) => (p.ref ? '' : shown ? p.text : veiled(p.text)))
  const value = (
    <span className="break-words">
      {parts.map((p, i) => {
        const next = parts[i + 1]
        // A step before a mark and before dots. It ends what stands before them, so a new line begins at the edge.
        const step = next && (next.ref ? marked(next.ref, refs, selfId) : texts[i + 1].startsWith('•')) && 'mr-1'
        return p.ref ? (
          <Path key={i} r={p.ref} refs={refs} selfId={selfId} className={step} />
        ) : (
          <span key={i} className={cn('text-fg-subtle', step)}>
            {texts[i]}
          </span>
        )
      })}
    </span>
  )
  if (list.unreadable.includes(v.key)) return <Tooltip content="Sealed">{value}</Tooltip>
  if (!resolved || broken) return value
  const now = (
    <span className="font-mono wrap-anywhere">
      <Followed>{hushed(resolved)}</Followed>
    </span>
  )
  return <Tooltip content={now}>{value}</Tooltip>
}

/** A reference: whose variable, and which. The part that is not there is amber. */
function Path({ r, refs, selfId, className }: { r: Reference; refs: References | undefined; selfId?: string; className?: string | false }) {
  const gone = refs && missing(refs, selfId, r)
  return (
    <>
      {/* The mark stays with the name, and a name that is longer than the line gives way for the variable's. */}
      <span className="inline-flex max-w-full items-center align-bottom">
        <Mark r={r} refs={refs} selfId={selfId} className="mr-1.5 inline-flex shrink-0" />
        {r.scope && (
          <>
            <span className={cn('truncate', gone === 'service' ? 'text-warning' : 'text-fg-muted')}>{r.scope}</span>
            <span className={gone === 'service' ? 'text-warning' : 'text-fg-muted'}>.</span>
          </>
        )}
      </span>
      {r.scope && <wbr />}
      <span className={cn(gone ? 'text-warning' : 'text-fg', className)}>
        <Name>{r.key}</Name>
      </span>
    </>
  )
}

/** What a reference has a mark of: a service, or the project's shared variables. */
function marked(r: Reference, refs: References | undefined, selfId?: string) {
  if (!refs) return undefined
  if (r.scope.toLowerCase() === 'shared') return 'shared'
  return r.scope ? scopeService(refs, r.scope) : refs.services.find((s) => s.id === selfId)
}

function Mark({ r, refs, selfId, className }: { r: Reference; refs: References | undefined; selfId?: string; className: string }) {
  const of = marked(r, refs, selfId)
  return of && <ReferenceMark service={of === 'shared' ? undefined : of} className={className} />
}

export function Dots() {
  return (
    <span aria-hidden className="tracking-[0.12em] text-fg-subtle select-none">
      ••••••••
    </span>
  )
}

/** Text as it is. A value breaks where the field that opens in its place breaks it. */
export function Plain({ followed, children }: { followed?: boolean; children: string }) {
  return (
    <span className={cn('line-clamp-4 whitespace-pre-wrap text-fg-muted', followed ? 'wrap-anywhere' : 'break-all')}>
      {followed ? <Followed>{children}</Followed> : <Code lang="value">{children}</Code>}
    </span>
  )
}

/** What stands for a value that is none. */
export function Word({ children }: { children: ReactNode }) {
  return <span className="flex h-5 items-center font-sans text-fg-subtle">{children}</span>
}

export function Sealed() {
  return (
    <span className="flex h-5 items-center gap-1.5 font-sans text-fg-muted">
      <LockKeyhole aria-hidden className="size-4 stroke-[1.75]" />
      Sealed
    </span>
  )
}

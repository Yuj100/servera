import { Eye, EyeOff } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useCopy } from '@/lib/clipboard'
import { cn } from '@/lib/cn'

/** The copy control that sits inside a field or block, as part of it rather than beside it. */
export function CopyInline({ value, label = 'Copy' }: { value: string; label?: string }) {
  const { copied, copy } = useCopy(value)
  return (
    <button
      type="button"
      aria-label={copied ? 'Copied' : label}
      onClick={copy}
      className={cn(
        'inline-flex h-7 min-w-14 shrink-0 items-center justify-center rounded-full px-2.5 text-caption font-medium transition-colors',
        copied ? 'text-fg-muted' : 'text-fg hover:bg-surface-3',
      )}
    >
      {copied ? 'Copied' : 'Copy'}
    </button>
  )
}

/** A read-only value with its copy button built in: IDs, tokens, secrets. */
export function CopyField({
  value,
  label = 'Copy',
  secret,
  id,
  className,
}: {
  value: string
  label?: string
  /** Masked until revealed, with an eye toggle in the field. */
  secret?: boolean
  id?: string
  className?: string
}) {
  const [shown, setShown] = useState(!secret)
  return (
    <div
      className={cn(
        'flex h-10 items-center gap-1 rounded-control bg-[var(--field)] pr-1.5 pl-3.5',
        className,
      )}
    >
      <input
        id={id}
        // "Copy the token" names the field too, unless it has a label of its own.
        aria-label={id ? undefined : label.replace(/^Copy ?(the )?/, '') || undefined}
        readOnly
        value={shown ? value : '•'.repeat(Math.min(value.length, 32))}
        onFocus={(e) => shown && e.currentTarget.select()}
        className="min-w-0 flex-1 bg-transparent font-mono text-body text-ellipsis text-fg outline-none"
      />
      {secret && (
        <button
          type="button"
          aria-label={shown ? 'Hide' : 'Show'}
          onClick={() => setShown((s) => !s)}
          className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fg-muted hover:bg-surface-3 hover:text-fg"
        >
          {shown ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
        </button>
      )}
      <CopyInline value={value} label={label} />
    </div>
  )
}

/** A snippet with a title bar naming what it is, and a copy button for its whole text. */
export function CodeBlock({
  title,
  code,
  tabs,
  copyValue,
  wrap,
}: {
  title?: string
  code: string
  tabs?: ReactNode
  /** What Copy puts on the clipboard when it differs from what is shown (e.g. masked secrets). */
  copyValue?: string
  wrap?: boolean
}) {
  return (
    <div className="overflow-hidden rounded-card bg-[var(--field)]">
      <div className="flex h-10 items-center gap-2 pr-1.5 pl-4">
        {tabs ?? <span className="text-caption font-medium text-fg-muted">{title}</span>}
        <span className="flex-1" />
        <CopyInline value={copyValue ?? code} label={`Copy ${title ?? 'snippet'}`} />
      </div>
      <pre className={cn('px-4 pb-3.5 font-mono text-caption leading-relaxed text-fg', wrap ? 'whitespace-pre-wrap' : 'overflow-x-auto')}>
        {/* A command goes on at a space, not after the hyphens of "--version". */}
        {wrap ? code.split(/(\s+)/).map((w, i) => (w.trim() ? <span key={i} className="inline-block max-w-full break-all">{w}</span> : w)) : code}
      </pre>
    </div>
  )
}

/** Tabs for a CodeBlock's title bar, when one snippet comes in several forms. */
export function CodeTabs<T extends string>({
  tabs,
  value,
  onChange,
}: {
  tabs: ReadonlyArray<readonly [T, string]>
  value: T
  onChange: (v: T) => void
}) {
  return (
    <div className="-ml-2 flex gap-1" role="tablist">
      {tabs.map(([id, label]) => (
        <button
          key={id}
          type="button"
          role="tab"
          aria-selected={value === id}
          onClick={() => onChange(id)}
          className={cn(
            'h-7 rounded-full px-2.5 text-caption font-medium transition-colors',
            value === id ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg',
          )}
        >
          {label}
        </button>
      ))}
    </div>
  )
}

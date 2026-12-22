import { ChevronsUpDown } from 'lucide-react'
import type { ReactNode } from 'react'
import { Row } from '@/components/Pane'
import { Done } from '@/components/ui/DoneButton'

/**
 * A choice that reads as the value of its row. The word is drawn as text, as wide as it is; the
 * browser's own list lies over it, unseen, and opens where it is pressed.
 */
function Quiet<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: ReadonlyArray<readonly [T, string]>; onChange: (v: T) => void }) {
  return (
    <span className="relative -mr-1 flex min-w-0 items-center gap-4 rounded-xs transition-colors hover:text-fg has-[select:focus-visible]:outline-3 has-[select:focus-visible]:outline-offset-4 has-[select:focus-visible]:outline-ring">
      <span aria-hidden className="min-w-0 truncate">
        {wordOf(options, value)}
      </span>
      <ChevronsUpDown aria-hidden className="size-4 shrink-0 text-fg-subtle" />
      <select aria-label={label} value={value} onChange={(e) => onChange(e.target.value as T)} className="absolute inset-x-0 -inset-y-2.5 w-full cursor-default appearance-none opacity-0">
        {options.map(([id, word]) => (
          <option key={id} value={id}>
            {word}
          </option>
        ))}
      </select>
    </span>
  )
}

const wordOf = <T extends string>(options: ReadonlyArray<readonly [T, string]>, value: T): string => options.find(([id]) => id === value)?.[1] ?? value

/** One setting on one line: its name, and what it is set to. It is saved when it changes, and says so. */
export function Setting<T extends string>({
  title,
  value,
  options,
  onChange,
  saved,
  locked,
  note,
  tone,
}: {
  title: string
  value: T
  options: ReadonlyArray<readonly [T, string]>
  onChange: (v: T) => void
  saved: boolean
  /** Not theirs to change: what it is set to is said all the same. */
  locked?: boolean
  note?: ReactNode
  tone?: 'danger' | 'warning' | 'change'
}) {
  return (
    <Row
      title={title}
      note={note}
      tone={tone}
      value={
        <span className="flex items-center gap-3">
          {saved && <Done>Saved</Done>}
          {locked ? wordOf(options, value) : <Quiet label={title} value={value} options={options} onChange={onChange} />}
        </span>
      }
    />
  )
}

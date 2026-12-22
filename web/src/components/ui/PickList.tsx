import { ChevronRight } from 'lucide-react'
import type { ReactNode } from 'react'

/** Which of several things to add: one list on the dialog's own surface, each a line that leads on. */
export function PickList({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className="-mx-3 -mb-2 flex flex-col">
      {children}
    </ul>
  )
}

export function Pick({ mark, title, note, onPress, disabled }: { mark?: ReactNode; title: string; note?: ReactNode; onPress: () => void; disabled?: boolean }) {
  return (
    <li>
      <button
        type="button"
        disabled={disabled}
        onClick={onPress}
        className="flex min-h-[52px] w-full items-center gap-4 rounded-control px-3 py-2.5 text-left transition-colors hover:bg-surface-2 disabled:pointer-events-none disabled:opacity-50"
      >
        {mark && <span className="flex size-5 shrink-0 items-center justify-center">{mark}</span>}
        <span className="min-w-0 flex-1">
          <span className="block truncate text-body font-medium">{title}</span>
          {note && <span className="mt-0.5 block text-caption break-words text-fg-muted">{note}</span>}
        </span>
        <ChevronRight className="size-4 shrink-0 text-fg-subtle" aria-hidden />
      </button>
    </li>
  )
}

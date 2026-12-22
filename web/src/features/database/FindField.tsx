import { X } from 'lucide-react'
import { useRef } from 'react'

/** Looks for a name in the list under it. */
export function FindField({ label, placeholder = label, value, onChange }: { label: string; placeholder?: string; value: string; onChange: (v: string) => void }) {
  const field = useRef<HTMLInputElement>(null)
  return (
    <div className="relative">
      <input
        ref={field}
        role="searchbox"
        aria-label={label}
        placeholder={placeholder}
        autoCapitalize="off"
        autoComplete="off"
        spellCheck={false}
        data-escape={value ? '' : undefined}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Escape' || !value) return
          e.stopPropagation()
          onChange('')
        }}
        className="h-9 w-full rounded-control bg-[var(--field)] pr-9 pl-3.5 text-body placeholder:text-fg-subtle focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)] focus:outline-none"
      />
      {value && (
        <button
          type="button"
          aria-label="Clear"
          onClick={() => {
            onChange('')
            field.current?.focus()
          }}
          className="absolute top-1 right-1 flex size-7 items-center justify-center rounded-full text-fg-muted transition-colors hover:text-fg"
        >
          <X className="size-3.5" />
        </button>
      )}
    </div>
  )
}

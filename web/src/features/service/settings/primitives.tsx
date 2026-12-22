import type { ReactNode } from 'react'
import { Switch } from '@/components/ui/Input'
import { cn } from '@/lib/cn'

/*
 * What a database's settings and a volume's page are still drawn with. A pane of settings is a Group
 * of rows (fields.tsx): once those are too, this goes.
 */

export function SettingsSection({ id, title, danger, children }: { id: string; title: string; icon?: ReactNode; danger?: boolean; last?: boolean; children: ReactNode }) {
  return (
    <section aria-labelledby={`settings-${id}-title`} className="pb-10">
      <h3 id={`settings-${id}-title`} className={cn('mb-4 text-subtitle font-semibold tracking-[-0.01em]', danger && 'text-danger')}>
        {title}
      </h3>
      <div className="flex flex-col gap-8">{children}</div>
    </section>
  )
}

/** One setting: a title, at most one line saying what it does, then its control. */
export function Setting({ title, description, action, children }: { title: string; description?: ReactNode; keywords?: string; action?: ReactNode; children?: ReactNode }) {
  return (
    <section>
      <header className="mb-2.5 flex items-start gap-3 px-1">
        <div className="min-w-0 flex-1">
          <h4 className="text-subtitle font-semibold tracking-[-0.01em]">{title}</h4>
          {description && <p className="mt-1 text-body text-fg-muted">{description}</p>}
        </div>
        {action}
      </header>
      {children}
    </section>
  )
}

/** An on/off setting as one row, switch on the right; what it enables opens below it. */
export function ToggleSetting({
  title,
  description,
  checked,
  onChange,
  disabled,
  children,
}: {
  title: string
  description?: string
  keywords?: string
  checked: boolean
  onChange: (v: boolean) => void
  disabled?: boolean
  children?: ReactNode
}) {
  return (
    <div className="pane divide-y divide-border overflow-hidden">
      <div className="flex min-h-[52px] items-center gap-4 px-5 py-2.5">
        <div className="min-w-0 flex-1">
          <h4 className="text-body font-medium">{title}</h4>
          {description && <p className="mt-0.5 text-caption text-fg-muted">{description}</p>}
        </div>
        <Switch label={title} checked={checked} onChange={onChange} disabled={disabled} />
      </div>
      {checked && children && <div className="px-5 py-4">{children}</div>}
    </div>
  )
}

/** A value on a track, with its reading beside the label. */
export function Slider({
  label,
  value,
  onChange,
  min,
  max,
  step,
  format,
}: {
  label: string
  value: number
  onChange: (v: number) => void
  min: number
  max: number
  step: number
  format: (v: number) => string
}) {
  const pct = ((value - min) / (max - min)) * 100
  return (
    <label className="flex flex-col gap-2.5">
      <span className="flex items-baseline justify-between text-body">
        <span className="text-fg-muted">
          {label} <span className="ml-1 font-semibold text-fg tabular-nums">{format(value)}</span>
        </span>
        <span className="text-caption text-fg-subtle tabular-nums">up to {format(max)}</span>
      </span>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        style={{ ['--pct' as string]: `${pct}%` }}
        className="settings-range h-5 w-full cursor-pointer appearance-none bg-transparent"
      />
    </label>
  )
}

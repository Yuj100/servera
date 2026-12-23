import { ChevronDown, Ellipsis, Minus, Plus } from 'lucide-react'
import { Children, useEffect, useId, useRef, useState, type ChangeEvent, type ComponentProps, type FocusEvent, type HTMLInputTypeAttribute, type KeyboardEvent, type ReactNode } from 'react'
import { Dot, Row } from '@/components/Pane'
import { Code } from '@/components/code/Code'
import { CopyButton } from '@/components/ui/CopyButton'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { FieldButton } from '@/components/ui/FieldButton'
import { IconButton } from '@/components/ui/IconButton'
import { Input, Switch } from '@/components/ui/Input'
import { MenuChoice, MenuChoices, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Spinner } from '@/components/ui/Spinner'
import { Tooltip } from '@/components/ui/Tooltip'
import { useUnsaved } from '@/features/variables/useUnsaved'
import { errorMessage } from '@/lib/api'
import { settingLabel, settingLang } from '@/lib/changes'
import { cn } from '@/lib/cn'
import { useFlash } from '@/lib/motion'
import type { Lang } from '@/lib/syntax'
import { isOn, isSet, valueAt, withValue, type SettingPath, type SettingValue } from './config'
import { wholeNumber, type Check } from './checks'
import { CommandInput } from './CommandInput'
import { Host } from './Host'
import { filterSuggestions } from './pathSuggestions'
import { SuggestPopover } from './Suggest'
import { comboboxProps, useSuggest } from './useSuggest'
import { useSave, useSettings, useWaiting } from './useSettings'

/*
 * The rows of a service's settings. A field saves when it is left, a switch or a choice at once; what
 * is saved and not deployed yet has a blue dot; what could not be saved says why under its control.
 */

/** Where an address can lead (?target=): what it holds comes into view and lights up once. */
export function Anchor({ id, className, children }: { id: string; className?: string; children: ReactNode }) {
  const { target, onShown } = useSettings()
  const ref = useRef<HTMLDivElement>(null)
  const [lit, light] = useFlash(1400)
  useEffect(() => {
    if (target !== id) return
    ref.current?.scrollIntoView({ block: 'center' })
    light()
    onShown()
  }, [target, id, light, onShown])
  return (
    <div ref={ref} className={cn('transition-colors duration-travel', lit && 'bg-surface-2', className)}>
      {children}
    </div>
  )
}

/** One setting: its name, and at its end its control, its value or its menu. */
export function SettingRow({
  id,
  title,
  hint,
  waiting,
  problem,
  htmlFor,
  wide,
  tall,
  value,
  className,
  ...row
}: Omit<ComponentProps<typeof Row>, 'title'> & {
  /** What an address calls it: the setting's path, or a word. */
  id: string
  title: ReactNode
  /** What the name means, for whoever points at it. */
  hint?: string
  /** It is saved and not deployed yet, and what runs instead. */
  waiting?: string
  problem?: string
  htmlFor?: string
  /** Its control is a field: in a column of its own, on a phone under the name. */
  wide?: boolean
  /** What it holds can take several lines: its name stands beside the first. */
  tall?: boolean
}) {
  const name = htmlFor ? <label htmlFor={htmlFor}>{title}</label> : <span>{title}</span>
  const opens = !!row.to || !!row.onPress
  return (
    <Anchor id={id}>
      <Row
        {...row}
        value={
          value != null && value !== false ? (
            <span
              className={cn(
                'block sm:max-w-80 sm:text-right',
                !wide && `text-right ${opens || row.children ? 'max-w-40' : 'max-w-48'}`,
                // What the row opens shows it whole; where nothing opens, it is whole here.
                opens ? 'max-sm:line-clamp-2 max-sm:text-balance max-sm:whitespace-normal sm:truncate' : '[overflow-wrap:anywhere] whitespace-normal',
              )}
            >
              {value}
            </span>
          ) : undefined
        }
        title={
          <span className="flex items-center gap-2">
            <span className="truncate">{hint ? <Tooltip content={hint}>{name}</Tooltip> : name}</span>
            {waiting && <Dot tone="change" label={waiting} className="animate-pop" />}
          </span>
        }
        className={cn(
          // Where there is not room for both, the field gives way and not its name.
          wide && 'sm:[&>span:first-child]:min-w-min sm:[&>span:last-child]:min-w-0 sm:[&>span:last-child]:shrink py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full',
          // Level with the first line of the field, or of the text where there is none.
          tall && (htmlFor ? 'sm:items-start sm:[&>span:first-child]:pt-2.5' : 'sm:py-4! sm:[&>span:first-child]:items-baseline'),
          className,
        )}
      />
      {problem && (
        <p role="alert" className="px-5 pb-3 text-caption break-words text-danger sm:ml-auto sm:w-85 sm:pl-0">
          {problem}
        </p>
      )}
    </Anchor>
  )
}

/** An address to take somewhere else, whole: on a phone it stands under its name. */
export function AddressRow({ address, ...row }: { id: string; title: string; hint?: string; note?: ReactNode; address: string }) {
  return (
    <SettingRow {...row} wide className="sm:min-h-[52px]">
      <span className="flex min-w-0 items-center gap-1 text-fg-muted">
        <span className="min-w-0 font-mono text-caption">
          <Host>{address}</Host>
        </span>
        <span className="-mr-2">
          <CopyButton value={address} label={`Copy ${address}`} />
        </span>
      </span>
    </SettingRow>
  )
}

/** The column every control of a pane stands in. */
export function Column({ children }: { children: ReactNode }) {
  return <span className="relative block w-full sm:w-80">{children}</span>
}

/** What else can be done with what a field holds, inside it at its end: MenuItems, behind ⋯. */
export function FieldMenu({ label, children }: { label: string; children: ReactNode }) {
  return (
    <span className="absolute inset-y-1 right-1">
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label={label} tooltip={false} size="sm">
            <Ellipsis className="size-[18px]" />
          </IconButton>
        </MenuTrigger>
        <MenuContent align="end">{children}</MenuContent>
      </MenuRoot>
    </span>
  )
}

interface Suggestions {
  items: string[]
  label: string
  mono?: boolean
  footer?: ReactNode
  /** Only those that contain what is typed. */
  narrows?: boolean
  onFocus?: () => void
}

interface FieldProps {
  /** The word for an empty field, which can be typed too. */
  placeholder?: string
  /** What can be typed, in the empty field in place of that word. */
  example?: string
  check?: Check
  /** What the number is in, inside the field at its end. */
  unit?: string
  /** What is typed into a shell or read by a machine. */
  mono?: boolean
  /** What a long one is written in; a command unless said. */
  lang?: Lang
  type?: HTMLInputTypeAttribute
  inputMode?: 'text' | 'numeric'
  maxLength?: number
  /** A command: it wraps, and the field grows with it. */
  long?: boolean
  /** A text of several lines: Enter begins one, and it saves when it is left or with ⌘ or Control and Enter. */
  lines?: boolean
  /** − and + at its end, and the arrow keys. */
  step?: { min: number; max: number }
  suggest?: Suggestions
  /** Shown, but not this person's to change. */
  locked?: boolean
  /** A logo inside the field, before what is typed. */
  icon?: ReactNode
  /** A FieldMenu. */
  menu?: ReactNode
}

/**
 * A setting that is typed. It saves when the field is left or Enter is pressed, and says so with a
 * check; Escape puts back what was saved. What cannot be saved stays in the field with the reason.
 */
export function FieldRow({
  id,
  title,
  hint,
  waiting,
  value,
  onSave,
  placeholder,
  example,
  check,
  unit,
  mono,
  lang = 'shell',
  type = 'text',
  inputMode,
  maxLength,
  long,
  lines,
  step,
  suggest: suggestions,
  locked,
  icon,
  menu,
}: FieldProps & { id: string; title: string; hint?: string; waiting?: string; value: string; onSave: (text: string) => Promise<unknown> }) {
  const { canEdit } = useSettings()
  const field = useId()
  const [draft, setDraft] = useState<string | null>(null)
  const [problem, setProblem] = useState<string>()
  const [saving, setSaving] = useState<string | null>(null)
  const [saved, flashSaved] = useFlash(1800)
  const text = draft ?? value
  useUnsaved(text !== value || saving !== null)

  const commit = (typed: string | null) => {
    if (typed === null) return
    // The word for an empty field can be typed too: "Automatic", "No limit".
    const next = [placeholder, placeholder?.split(', ')[0]].some((word) => word?.toLowerCase() === typed.trim().toLowerCase()) ? '' : typed.trim()
    if (next === saving) return
    if (next === value) {
      setDraft(null)
      setProblem(undefined)
      return
    }
    const wrong = check?.(next)
    setProblem(wrong)
    if (wrong) return
    setSaving(next)
    onSave(next)
      .then(
        () => {
          // Unless something else was typed in the meantime.
          setDraft((d) => (d === typed ? null : d))
          flashSaved()
        },
        (e: unknown) => setProblem(errorMessage(e)),
      )
      .finally(() => setSaving(null))
  }
  // Closing the page is a way of leaving the field too.
  const leave = useRef(() => {})
  const soon = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => {
    leave.current = () => commit(draft)
  })
  useEffect(
    () => () => {
      clearTimeout(soon.current)
      leave.current()
    },
    [],
  )
  /** Someone who steps to 4 passes 2 and 3: it is saved once they stop. */
  const move = (by: number) => {
    if (!step) return
    setDraft(String(Math.min(step.max, Math.max(step.min, (Number(text || placeholder) || step.min) + by))))
    setProblem(undefined)
    clearTimeout(soon.current)
    soon.current = setTimeout(() => leave.current(), 700)
  }

  const items = !suggestions ? [] : suggestions.narrows ? filterSuggestions(suggestions.items, text).filter((s) => s !== text) : suggestions.items
  const suggest = useSuggest(items, (s) => {
    setDraft(s)
    commit(s)
  })

  if (!canEdit || locked) {
    return (
      <SettingRow
        id={id}
        title={title}
        hint={hint}
        waiting={waiting}
        // On a phone a long one stands under its name.
        wide={value.length > 18}
        tall={value.length > 18}
        value={
          <span className="flex items-center gap-2 sm:justify-end">
            {icon}
            <span
              // It scrolls, so the keyboard has to reach it, and hear what it is.
              {...(lines && value && { tabIndex: 0, role: 'group', 'aria-label': title })}
              className={cn('min-w-0', mono && value && 'font-mono text-caption', lines && value && 'max-h-95 overflow-y-auto text-left whitespace-pre-wrap')}
            >
              {value && (long || lines) ? <Code lang={lang}>{value}</Code> : unit && /^\d+$/.test(value || placeholder || '') ? `${value || placeholder} ${unit}` : value || placeholder}
            </span>
          </span>
        }
      />
    )
  }
  const control = {
    id: field,
    maxLength,
    placeholder: example ?? placeholder,
    value: text,
    spellCheck: false,
    autoComplete: 'off',
    autoCapitalize: 'none',
    'aria-invalid': !!problem || undefined,
    'aria-description': problem ?? hint,
    className: cn(mono && 'font-mono placeholder:font-sans', !!icon && 'pl-10!', step ? 'pr-28!' : menu ? 'pr-11!' : (unit || saving !== null || saved) && 'pr-12!'),
    onFocus: () => {
      suggestions?.onFocus?.()
      suggest.show(true)
    },
    onChange: (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
      setDraft(e.target.value)
      setProblem(undefined)
      suggest.show(true)
    },
    onBlur: (e: FocusEvent) => {
      suggest.show(false)
      // Another window came to the front: the field was not left, and what is typed is not finished.
      if (document.activeElement !== e.target) commit(draft)
    },
    onKeyDown: (e: KeyboardEvent) => {
      if (suggest.onKeyDown(e)) return
      if (step && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
        e.preventDefault()
        move(e.key === 'ArrowUp' ? 1 : -1)
      }
      if (e.key === 'Enter' && (lines ? e.metaKey || e.ctrlKey : !e.shiftKey)) {
        e.preventDefault()
        suggest.show(false)
        commit(draft)
      }
      if (e.key === 'Escape' && draft !== null) {
        e.stopPropagation()
        setDraft(null)
        setProblem(undefined)
      }
    },
  }
  const input = long || lines ? <CommandInput lang={lang} lines={lines} {...control} /> : <Input type={type} inputMode={inputMode} {...control} {...(suggestions && comboboxProps(suggest))} />
  const state = saving !== null ? <Spinner className="size-3.5 animate-appear" label="Saving" /> : saved && <Saved />
  return (
    <SettingRow id={id} title={title} hint={hint} waiting={waiting} problem={problem} htmlFor={field} wide tall={long || lines}>
      <Column>
        {suggestions ? (
          <SuggestPopover suggest={suggest} items={items} label={suggestions.label} mono={suggestions.mono} footer={suggestions.footer}>
            {input}
          </SuggestPopover>
        ) : (
          input
        )}
        {icon && <span className="pointer-events-none absolute inset-y-0 left-3.5 flex w-4 items-center justify-center">{icon}</span>}
        {(state || !menu) && (
          <span className={cn('pointer-events-none absolute top-0 flex h-10 items-center text-body text-fg-subtle', step ? 'right-20' : 'right-3.5')}>{state || unit}</span>
        )}
        {!state && menu}
        {step && (
          <span className="absolute inset-y-1 right-1 flex">
            <IconButton label={`Fewer ${title.toLowerCase()}`} tooltip={false} size="sm" disabled={Number(text || placeholder) <= step.min} onClick={() => move(-1)}>
              <Minus className="size-4" />
            </IconButton>
            <IconButton label={`More ${title.toLowerCase()}`} tooltip={false} size="sm" disabled={Number(text || placeholder) >= step.max} onClick={() => move(1)}>
              <Plus className="size-4" />
            </IconButton>
          </span>
        )}
      </Column>
    </SettingRow>
  )
}

function Saved() {
  return (
    <span role="status">
      <DrawnCheck className="text-success" />
      <span className="sr-only">Saved</span>
    </span>
  )
}

type TextPath = { [P in SettingPath]: SettingValue<P> extends string | undefined ? P : never }[SettingPath]
type NumberPath = { [P in SettingPath]: SettingValue<P> extends number | undefined ? P : never }[SettingPath]
type SwitchPath = { [P in SettingPath]: SettingValue<P> extends boolean | undefined ? P : never }[SettingPath]

/** A setting that is text, by its path. */
export function TextRow({ path, title, hint, read = (text) => text, ...field }: FieldProps & { path: TextPath; title?: string; hint?: string; /** What is saved of what was typed. */ read?: (text: string) => string }) {
  const { config } = useSettings()
  const save = useSave()
  return (
    <FieldRow
      id={path}
      title={title ?? settingLabel(path)}
      hint={hint}
      lang={settingLang(path)}
      waiting={useWaiting([path])}
      value={(valueAt(config, path) as string | undefined) ?? ''}
      onSave={(text) => save.mutateAsync((c) => withValue(c, path, (read(text) || undefined) as never))}
      {...field}
    />
  )
}

/** A setting that is a number: whole and in a range, unless it is read and written in a way of its own. */
export function NumberRow({
  path,
  title,
  hint,
  min = 0,
  max = 0,
  read = Number,
  write = String,
  ...field
}: FieldProps & { path: NumberPath; title?: string; hint?: string; min?: number; max?: number; read?: (text: string) => number | undefined; write?: (n: number) => string }) {
  const { config } = useSettings()
  const save = useSave()
  const n = isSet(config, path) ? (valueAt(config, path) as number) : undefined
  return (
    <FieldRow
      id={path}
      title={title ?? settingLabel(path)}
      hint={hint}
      waiting={useWaiting([path])}
      value={n === undefined ? '' : write(n)}
      onSave={(text) => save.mutateAsync((c) => withValue(c, path, (text === '' ? undefined : read(text)) as never))}
      check={wholeNumber(min, max)}
      inputMode="numeric"
      {...field}
    />
  )
}

/** A setting that is on or off. */
export function SwitchRow({ path, title, hint }: { path: SwitchPath; title?: string; hint?: string }) {
  const { config, canEdit } = useSettings()
  const save = useSave()
  const name = title ?? settingLabel(path)
  const on = isOn(config, path)
  return (
    <SettingRow
      id={path}
      title={name}
      hint={hint}
      waiting={useWaiting([path])}
      problem={save.error ? errorMessage(save.error) : undefined}
      value={canEdit ? undefined : on ? 'On' : 'Off'}
    >
      {canEdit && <Switch label={name} checked={on} onChange={(next) => save.mutate((c) => withValue(c, path, next as never))} />}
    </SettingRow>
  )
}

export interface Option<T extends string> {
  value: T
  label: string
  icon?: ReactNode
  /** What it does, in the open menu only. */
  hint?: string
  disabled?: boolean
}

/** A setting with a few values: a field that opens a menu, where each says what it does. */
export function ChoiceRow<T extends string>({
  title,
  value,
  shown,
  options,
  placeholder,
  onPick,
  ...row
}: Omit<ComponentProps<typeof SettingRow>, 'title' | 'value' | 'children' | 'wide' | 'htmlFor'> & {
  title: string
  value: T
  /** What the field says, where that is more than the option's name. */
  shown?: string
  options: Array<Option<T>>
  /** Stands for a value that is none of the options. */
  placeholder?: string
  onPick: (v: T) => void
}) {
  const { canEdit } = useSettings()
  const field = useId()
  const now = options.find((o) => o.value === value)
  const says = shown || now?.label || placeholder
  if (!canEdit) return <SettingRow title={title} value={says} {...row} />
  return (
    <SettingRow title={title} htmlFor={field} wide {...row}>
      <Column>
        <MenuRoot>
          <MenuTrigger asChild>
            <FieldButton id={field} aria-label={`${title}: ${says}`} icon={now?.icon} empty={!now && !shown}>
              {says}
            </FieldButton>
          </MenuTrigger>
          <MenuContent align="start" labelledBy={field} className="w-(--radix-dropdown-menu-trigger-width)">
            <MenuChoices value={value} onChange={(v) => v !== value && onPick(v)}>
              {options.map((o) => (
                <MenuChoice key={o.value} value={o.value} icon={o.icon} hint={o.hint} disabled={o.disabled}>
                  {o.label}
                </MenuChoice>
              ))}
            </MenuChoices>
          </MenuContent>
        </MenuRoot>
      </Column>
    </SettingRow>
  )
}

interface Fold {
  id: string
  /** The settings that stand under it, in the same row. */
  brings?: SettingPath[]
  /** It has a value of its own. */
  set: boolean
  row: ReactNode
}

/**
 * What most services leave alone, folded at the end of a pane. A row that is set stands above the
 * fold, where it is seen; which ones do is decided when the pane opens, so none moves while it is used.
 */
export function Advanced({ rows }: { rows: Fold[] }) {
  const { target } = useSettings()
  const [shown] = useState(() => new Set(rows.filter((r) => r.set).map((r) => r.id)))
  const folded = rows.filter((r) => !shown.has(r.id))
  const [open, setOpen] = useState(false)
  // An address names a row in the fold: it opens for it.
  const [wanted, setWanted] = useState<string>()
  if (target !== wanted) {
    setWanted(target)
    if (folded.some((r) => [r.id, ...(r.brings ?? [])].some((id) => id === target))) setOpen(true)
  }
  return (
    <>
      {rows.filter((r) => shown.has(r.id)).map((r) => <Rows key={r.id}>{r.row}</Rows>)}
      {folded.length > 0 && (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="flex min-h-[52px] w-full items-center gap-4 px-5 py-2.5 text-left text-body font-medium text-fg-muted transition-colors hover:bg-surface-2/70 hover:text-fg focus-visible:-outline-offset-2"
        >
          <span className="flex-1">Advanced</span>
          <ChevronDown className={cn('-mr-1 size-4 shrink-0 text-fg-subtle transition-transform duration-surface', open && 'rotate-180')} aria-hidden />
        </button>
      )}
      {open && folded.map((r) => <Rows key={r.id} enter>{r.row}</Rows>)}
    </>
  )
}

/** A row, or a setting that brings a second one with it. */
function Rows({ children, enter }: { children: ReactNode; enter?: boolean }) {
  return Children.toArray(children).map((row, i) => (
    <div key={i} className={cn('divide-y divide-border', enter && 'animate-fade-in')}>
      {row}
    </div>
  ))
}

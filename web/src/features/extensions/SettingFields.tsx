import { useId } from 'react'
import { Row } from '@/components/Pane'
import { Field, Input } from '@/components/ui/Input'
import { useWants } from '@/components/ui/wants'
import type { ExtensionSetting } from '@/lib/extensions'
import { wants, type SettingDraft } from './settings'

interface Props {
  settings: ExtensionSetting[]
  draft: SettingDraft
  /** What the server said about one, by its name. */
  errors?: Record<string, string>
  onChange: (name: string, value: string) => void
}

const fieldOf = (s: ExtensionSetting, draft: SettingDraft) => ({
  value: draft[s.name] ?? s.value ?? '',
  type: s.secret ? 'password' : 'text',
  // What is there cannot be read again: it stays unless something is typed.
  placeholder: s.secret && s.set ? 'Unchanged' : undefined,
  autoComplete: s.secret ? 'new-password' : 'off',
  spellCheck: false,
})

/** The settings of an extension as rows of a pane, where they are asked for the first time. */
export function SettingRows({ settings, draft, errors, onChange }: Props) {
  return settings.map((s) => <SettingRow key={s.name} setting={s} draft={draft} error={errors?.[s.name]} onChange={onChange} />)
}

function SettingRow({ setting: s, draft, error, onChange }: { setting: ExtensionSetting; error?: string } & Pick<Props, 'draft' | 'onChange'>) {
  const id = useId()
  const { at, said } = useWants(wants(s, draft))
  const problem = error ?? said
  return (
    <div {...at}>
      <Row title={<label htmlFor={id}>{s.label}</label>} whole className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full">
        <span className="block w-full sm:w-80">
          <Input id={id} {...fieldOf(s, draft)} aria-required={s.required || undefined} aria-invalid={!!problem || undefined} aria-description={problem} onChange={(e) => onChange(s.name, e.target.value)} />
        </span>
      </Row>
      {problem && (
        <p role="alert" className="px-5 pb-3 text-caption break-words text-danger sm:ml-auto sm:w-85 sm:pl-0">
          {problem}
        </p>
      )}
    </div>
  )
}

/** The same in a dialog. */
export function SettingFields({ settings, draft, errors, onChange }: Props) {
  return settings.map((s) => (
    <Field key={s.name} label={s.label} htmlFor={`setting-${s.name}`} wants={wants(s, draft)} error={errors?.[s.name]}>
      <Input id={`setting-${s.name}`} {...fieldOf(s, draft)} aria-required={s.required || undefined} onChange={(e) => onChange(s.name, e.target.value)} />
    </Field>
  ))
}

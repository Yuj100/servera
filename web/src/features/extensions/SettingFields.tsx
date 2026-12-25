import { Plus } from 'lucide-react'
import type { ReactNode } from 'react'
import { ActionRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { Field, Input } from '@/components/ui/Input'
import { useWants } from '@/components/ui/wants'
import { cn } from '@/lib/cn'
import type { ExtensionSetting } from '@/lib/extensions'
import { groupsOf, settingsIn, wants, type SettingDraft } from './settings'

interface Props {
  settings: ExtensionSetting[]
  draft: SettingDraft
  /** What the server said about one, by its name. */
  errors?: Record<string, string>
  onChange: (name: string, value: string) => void
}

const idOf = (s: ExtensionSetting) => `setting-${s.name}`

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
  return (
    <FieldRow id={idOf(s)} label={s.label} wants={wants(s, draft)} error={error}>
      {(problem) => (
        <Input id={idOf(s)} {...fieldOf(s, draft)} aria-required={s.required || undefined} aria-invalid={!!problem || undefined} aria-description={problem} onChange={(e) => onChange(s.name, e.target.value)} />
      )}
    </FieldRow>
  )
}

interface FieldRowProps {
  id: string
  label: string
  wants?: string | false
  error?: string
  /** For a number. */
  narrow?: boolean
  children: (problem?: string) => ReactNode
}

/** A field at the end of a pane's row; what is wrong with it stands below it. */
export function FieldRow({ id, label, wants: wanted, error, narrow, children }: FieldRowProps) {
  const { at, said } = useWants(wanted)
  const problem = error ?? said
  return (
    <div {...at}>
      <Row title={<label htmlFor={id}>{label}</label>} whole className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full">
        <span className={cn('block w-full', narrow ? 'sm:w-24' : 'sm:w-80')}>{children(problem)}</span>
      </Row>
      {problem && (
        <p role="alert" className={cn('px-5 pb-3 text-caption break-words text-danger sm:ml-auto sm:w-85 sm:pl-0', narrow && 'sm:text-right')}>
          {problem}
        </p>
      )}
    </div>
  )
}

/** The same in a dialog. */
export function SettingFields({ settings, draft, errors, onChange }: Props) {
  return settings.map((s) => (
    <Field key={s.name} label={s.label} htmlFor={idOf(s)} wants={wants(s, draft)} error={errors?.[s.name]}>
      <Input id={idOf(s)} {...fieldOf(s, draft)} aria-required={s.required || undefined} onChange={(e) => onChange(s.name, e.target.value)} />
    </Field>
  ))
}

interface GroupProps extends Props {
  /** The groups that are there. */
  groups: string[]
  onGroups: (groups: string[]) => void
}

const addId = (group: string) => `add-${group}`

/** Adding and taking out a group. The button that was pressed goes away with it, so the focus goes to what came in its place. */
function useGroups({ settings, groups, onGroups }: Pick<GroupProps, 'settings' | 'groups' | 'onGroups'>) {
  const all = groupsOf(settings)
  const focus = (id: string) => requestAnimationFrame(() => document.getElementById(id)?.focus())
  return {
    // One may be gone from the file since it was added.
    there: groups.filter((g) => all.includes(g)),
    left: all.filter((g) => !groups.includes(g)),
    add: (group: string) => {
      onGroups([...groups, group])
      // A finger's keyboard would come up unasked.
      if (!window.matchMedia('(pointer: coarse)').matches) focus(idOf(settingsIn(settings, group)[0]))
    },
    remove: (group: string) => {
      onGroups(groups.filter((g) => g !== group))
      focus(addId(group))
    },
  }
}

/** Settings that are added group by group, as panes: only what was added is asked for. */
export function SettingGroupRows({ groups, onGroups, ...props }: GroupProps) {
  const { there, left, add, remove } = useGroups({ settings: props.settings, groups, onGroups })
  return (
    <>
      {there.map((g) => (
        <Group key={g} title={g} action={<RemoveGroup group={g} onRemove={remove} />}>
          <SettingRows {...props} settings={settingsIn(props.settings, g)} />
        </Group>
      ))}
      {left.length > 0 && (
        <Group>
          {left.map((g) => (
            <ActionRow key={g} id={addId(g)} icon={<Plus />} onPress={() => add(g)}>
              Add {g}
            </ActionRow>
          ))}
        </Group>
      )}
    </>
  )
}

/** The same in a dialog. */
export function SettingGroupFields({ groups, onGroups, ...props }: GroupProps) {
  const { there, left, add, remove } = useGroups({ settings: props.settings, groups, onGroups })
  return (
    <>
      {there.map((g) => (
        <fieldset key={g} aria-label={g} className="flex flex-col gap-4">
          <div className="flex items-center justify-between gap-3">
            <span className="text-body font-medium">{g}</span>
            <RemoveGroup group={g} onRemove={remove} />
          </div>
          <SettingFields {...props} settings={settingsIn(props.settings, g)} />
        </fieldset>
      ))}
      {left.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {left.map((g) => (
            <Button key={g} id={addId(g)} size="sm" onClick={() => add(g)}>
              <Plus /> Add {g}
            </Button>
          ))}
        </div>
      )}
    </>
  )
}

function RemoveGroup({ group, onRemove }: { group: string; onRemove: (group: string) => void }) {
  return (
    <Button size="sm" className="ml-auto" aria-label={`Remove ${group}`} onClick={() => onRemove(group)}>
      Remove
    </Button>
  )
}

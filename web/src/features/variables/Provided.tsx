import { ChevronRight, Globe } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, Group } from '@/components/Pane'
import { CopyButton } from '@/components/ui/CopyButton'
import { cn } from '@/lib/cn'
import { isFact } from '@/lib/references'
import type { ExtensionVariable } from '@/lib/types'
import { Line, NameText, valueButton, valueText } from './Line'
import { named } from './model'
import { Dots, Plain, Sealed, Word } from './Value'

interface Props {
  /** Those of the project, which are changed in its settings. */
  shared: string[]
  /** Those of Servera. */
  names: string[]
  values: Record<string, string>
  /** Names whose value nobody may read. */
  sealed: string[]
  find: string
  shown: boolean
}

/** What a service receives beside its own variables: one folded row, since nobody has to do anything with them here. */
export function Provided({ shared, names, values, sealed, find, shown }: Props) {
  const [open, setOpen] = useState(false)
  // Looked for by name, the ones that match show without a press.
  const match = (all: string[]) => (find ? all.filter((n) => named(n, find)) : all)
  const [ours, theirs] = [match(shared), match(names)]
  if (ours.length + theirs.length === 0) return null
  const unfolded = open || !!find
  return (
    <>
      <ActionRow icon={<ChevronRight aria-hidden className={cn('transition-[rotate]', unfolded && 'rotate-90')} />} onPress={() => setOpen(!unfolded)}>
        <span>
          <span className="sr-only">{unfolded ? 'Hide the ' : 'Show the '}</span>
          {[ours.length > 0 && `${ours.length} shared`, theirs.length > 0 && `${theirs.length} from Servera`].filter(Boolean).join(', ')}
        </span>
      </ActionRow>
      {unfolded && (
        <div role="list" className="divide-y divide-border animate-fade-in">
          {[...ours, ...theirs].map((name, i) => (
            <ProvidedRow key={name} name={name} value={values[name] ?? ''} shown={shown} shared={i < ours.length} sealed={sealed.includes(name)} />
          ))}
        </div>
      )}
    </>
  )
}

/** What extensions added to the service, under the name of each. Only the extension changes it, and nobody reads it. */
export function FromExtensions({ added, find }: { added: ExtensionVariable[]; find: string }) {
  const listed = find ? added.filter((v) => named(v.key, find)) : added
  return [...new Set(listed.map((v) => v.extensionId))].map((id) => {
    const its = listed.filter((v) => v.extensionId === id)
    return (
      <Group key={id} title={its[0].extension} className="mt-10">
        <div role="list" className="divide-y divide-border">
          {its.map((v) => (
            <Line key={v.key} name={<NameText quiet>{v.key}</NameText>} value={<div className={valueText}>{v.live ? <Sealed /> : <Word>At the Next Deployment</Word>}</div>} />
          ))}
        </div>
      </Group>
    )
  })
}

/** Its name and value. A name or an address stands in the open; what lets someone in is behind dots. */
function ProvidedRow({ name, value, shown, shared, sealed }: { name: string; value: string; shown: boolean; shared: boolean; sealed: boolean }) {
  const [seen, setSeen] = useState(false)
  const secret = (shared || !isFact(name)) && !shown && value !== ''
  const written = sealed ? <Sealed /> : value === '' ? <Word>Empty</Word> : <Plain followed>{value}</Plain>
  return (
    <Line
      name={
        <span className="flex items-start gap-2">
          <NameText quiet>{name}</NameText>
          {shared && (
            <span title="Shared by the project" className="flex h-9 items-center">
              <Globe role="img" aria-label="Shared by the project" className="size-4 shrink-0 text-fg-muted" />
            </span>
          )}
        </span>
      }
      onPress={secret ? () => setSeen(!seen) : undefined}
      value={
        secret ? (
          <button type="button" data-value aria-label={seen ? `Hide ${name}` : `Show ${name}`} className={cn(valueText, valueButton)}>
            {seen ? written : <Dots />}
          </button>
        ) : (
          <div className={cn(valueText, 'select-text')}>{written}</div>
        )
      }
      end={
        value && (
          <span className="-mr-2 flex opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100">
            <CopyButton value={value} label={`Copy ${name}`} />
          </span>
        )
      }
    />
  )
}

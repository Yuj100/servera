import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { ActionRow } from '@/components/Pane'
import { CopyButton } from '@/components/ui/CopyButton'
import { cn } from '@/lib/cn'
import { isFact } from '@/lib/references'
import { Line, NameText, valueButton, valueText } from './Line'
import { named } from './model'
import { Dots, Plain, Word } from './Value'

/** The variables Servera provides a service: one folded row, since nobody has to do anything with them. */
export function Provided({ names, values, find, shown }: { names: string[]; values: Record<string, string>; find: string; shown: boolean }) {
  const [open, setOpen] = useState(false)
  // Looked for by name, the ones that match show without a press.
  const listed = find ? names.filter((n) => named(n, find)) : names
  if (listed.length === 0) return null
  const unfolded = open || !!find
  return (
    <>
      <ActionRow icon={<ChevronRight aria-hidden className={cn('transition-[rotate]', unfolded && 'rotate-90')} />} onPress={() => setOpen(!unfolded)}>
        <span>
          <span className="sr-only">{unfolded ? 'Hide the ' : 'Show the '}</span>
          {listed.length} from Servera
        </span>
      </ActionRow>
      {unfolded && (
        <div role="list" className="divide-y divide-border animate-fade-in">
          {listed.map((name) => (
            <ProvidedRow key={name} name={name} value={values[name] ?? ''} shown={shown} />
          ))}
        </div>
      )}
    </>
  )
}

/** Its name and value. A name or an address stands in the open; what lets someone in is behind dots. */
function ProvidedRow({ name, value, shown }: { name: string; value: string; shown: boolean }) {
  const [seen, setSeen] = useState(false)
  const secret = !isFact(name) && !shown && value !== ''
  const written = value === '' ? <Word>Empty</Word> : <Plain followed>{value}</Plain>
  return (
    <Line
      name={<NameText quiet>{name}</NameText>}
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

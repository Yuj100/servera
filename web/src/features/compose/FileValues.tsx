import { useState } from 'react'
import { ActionRow } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import type { ComposeVariable } from '@/lib/types'
import { madeHere, randomSecret } from './values'

/**
 * What the file leaves open (its ${VARIABLES}), a field each. Secrets that only the file's own
 * services share are made here; those with a default wait behind one row.
 */
export function FileValues({
  variables,
  typed,
  onType,
  asked,
  className,
}: {
  variables: ComposeVariable[]
  typed: Record<string, string>
  onType: (name: string, value: string) => void
  /** The import was pressed: what is still empty says so. */
  asked: boolean
  className?: string
}) {
  const [all, setAll] = useState(false)
  if (variables.length === 0) return null
  const open = variables.filter((v) => v.required)
  const set = variables.filter((v) => !v.required)
  // What has to be typed stands before what is made here.
  const shown = [...open.filter((v) => !madeHere(v)), ...open.filter(madeHere), ...(all ? set : [])]
  return (
    <section id="values" aria-label="Values" tabIndex={-1} className={cn('pane divide-y divide-border outline-none', className)}>
      {shown.map((v) => {
        const value = typed[v.name] ?? ''
        const made = madeHere(v)
        const offer = v.secret && v.required && !made && !value
        return (
          <div key={v.name} className="flex min-h-[52px] items-center gap-4 px-5 py-1.5">
            <label htmlFor={`value-${v.name}`} title={v.usedBy.length > 0 ? `Used by ${v.usedBy.join(', ')}` : undefined} className="min-w-0 flex-1 font-mono text-caption font-medium break-words">
              {/* A long name breaks after an underscore. */}
              {v.name.split(/(?<=_)/).map((part, i) => (
                <span key={i}>
                  {part}
                  <wbr />
                </span>
              ))}
            </label>
            <span className="relative w-1/2 max-w-56 shrink-0">
              <Input
                id={`value-${v.name}`}
                value={value}
                placeholder={made ? 'Generated' : v.required ? 'Required' : v.default || 'Empty'}
                onChange={(e) => onType(v.name, e.target.value)}
                aria-invalid={(asked && v.required && !made && !value.trim()) || undefined}
                aria-required={v.required && !made}
                autoComplete="off"
                spellCheck={false}
                className={cn(value && 'font-mono text-caption', offer && 'pr-24 max-md:placeholder:text-transparent')}
              />
              {offer && (
                <Button variant="ghost" size="xs" className="absolute top-1.5 right-1.5" aria-label={`Generate ${v.name}`} onClick={() => onType(v.name, randomSecret())}>
                  Generate
                </Button>
              )}
            </span>
          </div>
        )
      })}
      {set.length > 0 && !all && <ActionRow onPress={() => setAll(true)}>{set.length === 1 ? 'Change 1 Default' : `Change ${set.length} Defaults`}</ActionRow>}
    </section>
  )
}

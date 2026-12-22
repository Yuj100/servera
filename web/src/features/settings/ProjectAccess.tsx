import { useMemo, useState } from 'react'
import { ProjectLogo } from '@/components/ProjectLogo'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { Input } from '@/components/ui/Input'
import { Segmented } from '@/components/ui/Tabs'
import type { ProjectListItem } from '@/lib/types'

/** Past this many, projects are searched rather than read. */
const SEARCH_FROM = 8

/** Which projects a token reaches: all of them, later ones too (null), or only the ones that are ticked. */
export function ProjectAccess({ projects, value, onChange }: { projects: ProjectListItem[]; value: string[] | null; onChange: (ids: string[] | null) => void }) {
  const [query, setQuery] = useState('')
  const q = query.trim().toLowerCase()
  const rows = useMemo(() => projects.filter((p) => p.name.toLowerCase().includes(q)).sort((a, b) => a.name.localeCompare(b.name)), [projects, q])
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 flex w-full items-center text-body font-medium">Projects</legend>
      <Segmented
        label="Projects"
        value={value ? 'some' : 'all'}
        onChange={(v) => onChange(v === 'all' ? null : (value ?? []))}
        className="self-start"
        options={[
          { value: 'all', label: 'All Projects' },
          { value: 'some', label: 'Only Some' },
        ]}
      />
      {value && (
        <div className="animate-expand">
          {projects.length > SEARCH_FROM && (
            <Input type="search" aria-label="Search projects" placeholder="Search" value={query} onChange={(e) => setQuery(e.target.value)} className="mb-1" />
          )}
          <ul className="-mx-2.5 max-h-56 overflow-y-auto">
            {rows.map((p) => {
              const on = value.includes(p.id)
              return (
                <li key={p.id}>
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={on}
                    onClick={() => onChange(on ? value.filter((id) => id !== p.id) : [...value, p.id])}
                    className="flex h-10 w-full items-center gap-3 rounded-control px-2.5 text-left text-body transition-colors hover:bg-surface-2"
                  >
                    <CheckboxMark checked={on} />
                    <ProjectLogo logo={p.logo} size="sm" />
                    <span className="min-w-0 flex-1 truncate">{p.name}</span>
                  </button>
                </li>
              )
            })}
            {rows.length === 0 && <li className="px-2.5 py-2.5 text-body text-fg-muted">No project by that name</li>}
          </ul>
        </div>
      )}
    </fieldset>
  )
}

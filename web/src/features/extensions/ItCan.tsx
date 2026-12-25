import { Bell, Blocks, Boxes, Braces, Globe, Link2, ScrollText, type LucideIcon } from 'lucide-react'
import { Group, Row } from '@/components/Pane'
import type { ExtensionPreview } from '@/lib/extensions'
import { listed } from '@/lib/format'

const ICONS: Record<string, LucideIcon> = { services: Boxes, logs: ScrollText, needs: Bell, 'own-variables': Braces }

/** Everything an extension may do once it is installed. The sentences are Servera's, never its own. */
export function ItCan({ preview: p }: { preview: Pick<ExtensionPreview, 'grants' | 'links' | 'public' | 'variables' | 'notes'> }) {
  return (
    <div>
      <Group title="It Can">
        {p.grants.map((g) => {
          const Icon = ICONS[g.permission] ?? Blocks
          return (
            <Row
              key={g.permission}
              lead={<Icon className="size-5" aria-hidden />}
              title={g.title}
              whole
              note={
                <>
                  {g.note}
                  {g.permission === 'own-variables' && p.variables.length > 0 && <span className="mt-0.5 flex flex-wrap gap-x-4 font-mono wrap-anywhere">{p.variables.map((v) => <span key={v}>{v}</span>)}</span>}
                </>
              }
            />
          )
        })}
        {p.public && <Row lead={<Globe className="size-5" aria-hidden />} title="Be reached from the internet" whole note="It gets an address of its own." />}
        {p.links.length > 0 && <Row lead={<Link2 className="size-5" aria-hidden />} title="Show links to other sites" whole note={<span className="wrap-anywhere">{listed(p.links)}</span>} />}
      </Group>
      <div className="mt-3 flex flex-col gap-1 px-1 text-caption text-pretty wrap-anywhere text-fg-muted">
        {p.notes.map((n) => (
          <p key={n}>{n}</p>
        ))}
        <p>Servera cannot limit what it does on the internet.</p>
      </div>
    </div>
  )
}

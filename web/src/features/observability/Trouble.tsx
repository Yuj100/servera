import type { LinkProps } from '@tanstack/react-router'
import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { relativeTime } from '@/lib/format'
import type { Failure } from './failures'
import { Unfold } from './Unfold'
import { useNow } from './useNow'
import type { View } from './view'

/** As many as say what is wrong without pushing the charts away. */
const FIRST = 3

/**
 * What went wrong, above the charts and only when something did: a service, what it said, and the way
 * to it. It opens and closes softly, since it comes while someone looks at what stands under it.
 */
export function Trouble({ failures, silent, view }: { failures: Failure[]; silent: string[]; view: View }) {
  const [all, setAll] = useState(false)
  const now = useNow()
  const any = failures.length + silent.length > 0
  // What it said stays while it closes.
  const [kept, setKept] = useState({ failures, silent })
  if (any && (kept.failures !== failures || kept.silent !== silent)) setKept({ failures, silent })
  const rest = kept.failures.length - FIRST
  // Showing one more takes the room of saying so.
  const shown = all || rest === 1 ? kept.failures : kept.failures.slice(0, FIRST)
  return (
    <Unfold open={any}>
      <section aria-label="Errors" className="pane mb-3 divide-y divide-border overflow-hidden">
        {kept.silent.map((name) => (
          <Row key={name} title={name} note="This server did not answer, its requests are missing here" tone="warning" />
        ))}
        {shown.map((f) => (
          <Row
            key={f.serviceId}
            title={
              <>
                {f.service}
                <span className="ml-2 font-normal text-fg-muted sm:hidden">{relativeTime(f.at, now)}</span>
              </>
            }
            note={<span className="line-clamp-2">{[f.requests, f.words].filter(Boolean).join(' · ')}</span>}
            tone="danger"
            value={<span className="max-sm:hidden">{[f.errors, relativeTime(f.at, now)].filter(Boolean).join(' · ')}</span>}
            to={place(f, view)}
          />
        ))}
        {shown.length < kept.failures.length && (
          <ActionRow icon={<ChevronDown />} onPress={() => setAll(true)}>
            Show {rest} More
          </ActionRow>
        )}
      </section>
    </Unfold>
  )
}

/** The service's Logs: the errors it wrote, or the requests that failed without a word. */
function place(f: Failure, view: View): LinkProps {
  return {
    to: '/projects/$projectId',
    params: { projectId: view.projectId },
    search: { env: view.envId, service: f.serviceId, tab: 'logs', ...(f.words ? { q: '@level:error', from: `${view.hours}h` } : { target: '5xx' }) },
  }
}

import type { LinkProps } from '@tanstack/react-router'
import { ChevronDown } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { relativeTime } from '@/lib/format'
import { useNow } from '@/lib/useNow'
import type { Failure } from './failures'
import { Unfold } from './Unfold'
import type { Failures } from './useFailures'
import type { View } from './view'

/** As many as say what is wrong without pushing the charts away. */
const FIRST = 3

/**
 * What went wrong, above the charts and only when something did: a service, what it said, and the way
 * to it. It opens and closes softly, since it comes while someone looks at what stands under it.
 * `children` stand under it as long as it does.
 */
export function Trouble({ trouble: { failures, silent, unread, retry }, view, children }: { trouble: Failures; view: View; children?: ReactNode }) {
  const [all, setAll] = useState(false)
  const now = useNow(30_000)
  const any = unread || failures.length + silent.length > 0
  // What it said stays while it closes.
  const [kept, setKept] = useState({ failures, silent, unread })
  if (any && (kept.failures !== failures || kept.silent !== silent || kept.unread !== unread)) setKept({ failures, silent, unread })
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
        {kept.unread && (
          <Row title="Errors cannot be read">
            <Retry onRetry={retry} />
          </Row>
        )}
      </section>
      {children}
    </Unfold>
  )
}

function Retry({ onRetry }: { onRetry: () => Promise<unknown> }) {
  const [trying, setTrying] = useState(false)
  return (
    <Button
      size="sm"
      loading={trying}
      onClick={() => {
        setTrying(true)
        void onRetry().finally(() => setTrying(false))
      }}
    >
      Try Again
    </Button>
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

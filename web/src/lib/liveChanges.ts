// Live changes: what an AI agent, the CLI, a teammate or a finishing deploy changes appears while
// the dashboard is open. The server streams which project and resource changed (ids, never content);
// the queries that touch them are refreshed, in one batch when several arrive together.
import { useQueryClient, type Query } from '@tanstack/react-query'
import { useEffect } from 'react'
import { nobodyAnswers, onAnswering } from './answers'
import { streamUrls } from './api'
import { openStream } from './stream'

interface LiveChange {
  project?: string
  kind: string
  action: string
  target?: string
}

/** Kinds whose queries are not scoped to a project. */
const installationKeys: Record<string, string[]> = {
  node: ['nodes'],
  settings: ['settings', 'setup'],
  system: ['system'],
  notification_channel: ['settings'],
  needs: ['needs'],
  approval: ['approvals', 'needs'],
  extension: ['extensions', 'needs'],
}

/** What never changes while a page is open (the templates, a file that was read) is not read again. */
const ages = (q: Query) => !q.observers.some((o) => o.options.staleTime === Infinity)

export function useLiveChanges() {
  const qc = useQueryClient()
  useEffect(() => {
    let flush: ReturnType<typeof setTimeout> | undefined
    let pending: LiveChange[] = []
    let missedUntil = 0

    const refresh = () => {
      const batch = pending
      pending = []
      if (missedUntil) {
        const until = missedUntil
        missedUntil = 0
        void qc.invalidateQueries({ predicate: (q) => ages(q) && q.state.dataUpdatedAt < until })
      }
      if (batch.length === 0) return
      const ids = new Set<string>()
      const roots = new Set<string>(['projects', 'deleted'])
      for (const c of batch) {
        if (c.project) ids.add(c.project)
        if (c.target) ids.add(c.target)
        for (const k of installationKeys[c.kind] ?? []) roots.add(k)
        if (c.project) {
          // The open service panel's queries (domains, variables, deployments…) are keyed by the
          // service, which a domain's or a variable's event does not name; only open ones refetch.
          roots.add('service')
          roots.add('shared-variables')
        }
      }
      void qc.invalidateQueries({
        predicate: (q: Query) => {
          const key = q.queryKey as unknown[]
          return roots.has(String(key[0])) || key.some((part) => typeof part === 'string' && ids.has(part))
        },
      })
    }

    const soon = () => {
      clearTimeout(flush)
      flush = setTimeout(refresh, 250)
    }
    // What changed while nothing was heard is not told afterwards: everything read before that is read again.
    const catchUp = (until: number) => {
      missedUntil = until
      soon()
    }

    const end = openStream(
      streamUrls.changes(),
      (es) =>
        es.addEventListener('change', (e) => {
          try {
            pending.push(JSON.parse((e as MessageEvent<string>).data) as LiveChange)
          } catch {
            return
          }
          soon()
        }),
      { open: (until) => until && catchUp(until) },
    )
    const stopHearing = onAnswering(() => !nobodyAnswers() && catchUp(Date.now()))
    return () => {
      end()
      stopHearing()
      clearTimeout(flush)
    }
  }, [qc])
}

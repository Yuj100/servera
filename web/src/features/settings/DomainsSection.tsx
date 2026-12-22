import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Group } from '@/components/Pane'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { pluralize } from '@/lib/format'
import { keys, meQuery } from '@/lib/queries'
import type { DomainsState } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { AddressRow } from './AddressRow'
import { CloudflareRow } from './CloudflareSection'
import { AddressDialog } from './domains/AddressDialog'
import { moveNote } from './domains/move'
import { OldAddresses } from './domains/OldAddresses'
import { PublishRow, StopPublishingRow } from './domains/PublishDialog'

/** What the open dialog is about: an address to change, or the ones from before (again: they are in the way of a new change). */
type What = 'panel' | 'base' | 'old' | 'again'

/**
 * Settings → Domains: where the dashboard is, the domain new services get their addresses under
 * (ADR 0095), and Cloudflare. A row says more than its address only while something is on its way or
 * wrong; everything there is to do is in the dialog it opens.
 */
export function DomainsSection() {
  const [dialog, setDialog] = useState<{ open: boolean; what: What; n: number }>({ open: false, what: 'panel', n: 0 })
  const openDialog = (what: What) => setDialog((x) => ({ open: true, what, n: x.n + 1 }))
  const setOpen = (open: boolean) => setDialog((x) => ({ ...x, open }))
  const old = dialog.what === 'old' || dialog.what === 'again'
  const changing = dialog.open && !old
  const st = useQuery({
    queryKey: keys.domainsSettings,
    // While its dialog is open the new names are looked for now, not when the server's own round comes.
    queryFn: async () => {
      const d = await api.domainsSettings()
      return changing && d.move && !d.move.proven ? api.checkDomainMove().catch(() => d) : d
    },
    refetchInterval: (q) => (q.state.data?.move ? 5000 : q.state.data?.previous ? 15_000 : false),
  })
  const isPrivate = useQuery(meQuery).data?.door === 'none'
  const failure = useFailure(st)

  if (failure) return <PageError error={failure} onRetry={() => void st.refetch()} />
  if (!st.data) return <SkeletonRows rows={3} />
  const d = st.data
  // Published at its free name, the names are what they are: a domain of one's own is published instead.
  const fixed = d.fixed || (d.free && d.tunnel)

  return (
    <>
      <Group>
        <PublishRow name={d.free ? d.panel : undefined} />
        {/* A private installation has names too, but they lead nowhere: they are no addresses yet. */}
        {!isPrivate && (
          <>
            <AddressRow title="Dashboard" address={d.panel} {...rowOf(d, 'panel')} onPress={fixed ? undefined : () => openDialog(d.previous ? 'again' : 'panel')} />
            <AddressRow title="New services" address={`*.${d.base}`} {...rowOf(d, 'base')} onPress={fixed ? undefined : () => openDialog(d.previous ? 'again' : 'base')} />
          </>
        )}
        {d.previous && <OldRow d={d} onPress={() => openDialog('old')} />}
        <CloudflareRow />
        <StopPublishingRow />
      </Group>
      {(d.move || !d.previous) && <AddressDialog key={`change-${dialog.n}`} d={d} field={dialog.what === 'base' ? 'base' : 'panel'} open={changing} onOpenChange={setOpen} />}
      <OldAddresses key={`old-${dialog.n}`} d={d} again={dialog.what === 'again'} open={dialog.open && old} onOpenChange={setOpen} />
    </>
  )
}

/** What an address says besides itself: where it is on its way to, or what is wrong with it. */
function rowOf(d: DomainsState, which: 'panel' | 'base'): { note?: string; tone?: 'warning' | 'danger' } {
  const move = moveNote(d, which)
  if (move) return { note: move.text, tone: move.tone }
  if (which === 'base') return {}
  if (d.fixed) return { note: 'Set by SERVERA_PUBLIC_URL on the server' }
  if (d.freeNameError) return { note: `This free name could not be renewed: ${d.freeNameError}. It stays for 30 days, and Servera tries again by itself.`, tone: 'danger' }
  return {}
}

/** The addresses from before a move, for as long as they answer. */
function OldRow({ d, onPress }: { d: DomainsState; onPress: () => void }) {
  const left = (d.todo ?? []).filter((t) => t.state === 'pending').length
  return (
    <AddressRow
      title="Old addresses"
      address={d.previous!.panel !== d.panel ? d.previous!.panel : `*.${d.previous!.base}`}
      note={left > 0 ? `${pluralize(left, 'thing still uses', 'things still use')} them` : undefined}
      tone="warning"
      onPress={onPress}
    />
  )
}

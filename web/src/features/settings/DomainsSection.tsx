import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Group, Row } from '@/components/Pane'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { pluralize } from '@/lib/format'
import { keys, meQuery } from '@/lib/queries'
import type { DomainsState } from '@/lib/types'
import { CloudflareRow } from './CloudflareSection'
import { AddressDialog } from './domains/AddressDialog'
import { moveNote } from './domains/move'
import { OldAddresses } from './domains/OldAddresses'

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

  if (st.isPending) return <SkeletonRows rows={3} />
  if (st.isError) return <PageError message={errorMessage(st.error)} onRetry={() => void st.refetch()} />
  const d = st.data

  return (
    <>
      <Group>
        <Address title="Dashboard" address={d.panel} {...rowOf(d, 'panel', isPrivate)} onPress={isPrivate || d.fixed ? undefined : () => openDialog(d.previous ? 'again' : 'panel')} />
        <Address title="New Services" address={`*.${d.base}`} {...rowOf(d, 'base', isPrivate)} onPress={isPrivate || d.fixed ? undefined : () => openDialog(d.previous ? 'again' : 'base')} />
        {d.previous && <OldRow d={d} onPress={() => openDialog('old')} />}
        <CloudflareRow />
      </Group>
      {(d.move || !d.previous) && <AddressDialog key={`change-${dialog.n}`} d={d} field={dialog.what === 'base' ? 'base' : 'panel'} open={changing} onOpenChange={setOpen} />}
      <OldAddresses key={`old-${dialog.n}`} d={d} again={dialog.what === 'again'} open={dialog.open && old} onOpenChange={setOpen} />
    </>
  )
}

/** What an address says besides itself: where it is on its way to, or what is wrong with it. */
function rowOf(d: DomainsState, which: 'panel' | 'base', isPrivate: boolean): { note?: string; tone?: 'warning' | 'danger' } {
  const move = moveNote(d, which)
  if (move) return { note: move.text, tone: move.tone }
  if (which === 'base') return {}
  if (isPrivate) return { note: 'Opens on this computer only, until it is published' }
  if (d.fixed) return { note: 'Set by SERVERA_PUBLIC_URL on the server' }
  if (d.freeNameError) return { note: `This free name could not be renewed: ${d.freeNameError}. It stays for 30 days, and Servera tries again by itself.`, tone: 'danger' }
  return {}
}

/** One address: at the end of its row, or under its name where the screen is narrow. */
function Address({ title, address, note, tone, onPress }: { title: string; address: string; note?: string; tone?: 'warning' | 'danger'; onPress?: () => void }) {
  return (
    <Row
      title={
        <>
          {title}
          <span className="block font-normal break-all whitespace-normal text-fg-muted sm:hidden">{address}</span>
        </>
      }
      note={note}
      tone={tone}
      value={<span className="block max-w-96 truncate max-sm:hidden">{address}</span>}
      onPress={onPress}
    >
      {/* Where the others have a chevron, so that every address ends at one line. */}
      {!onPress && <span aria-hidden className="w-3 max-sm:hidden" />}
    </Row>
  )
}

/** The addresses from before a move, for as long as they answer. */
function OldRow({ d, onPress }: { d: DomainsState; onPress: () => void }) {
  const left = (d.todo ?? []).filter((t) => t.state === 'pending').length
  return (
    <Address
      title="Old Addresses"
      address={d.previous!.panel !== d.panel ? d.previous!.panel : `*.${d.previous!.base}`}
      note={left > 0 ? `${pluralize(left, 'thing still uses', 'things still use')} them` : undefined}
      tone="warning"
      onPress={onPress}
    />
  )
}

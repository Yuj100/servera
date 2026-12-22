import { ChevronDown, Plus, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, Group, Row } from '@/components/Pane'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { MenuFacts } from '@/features/settings/MenuFacts'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { absoluteTime, relativeTime } from '@/lib/format'
import { useFresh } from '@/lib/motion'
import { useRevokeToken, useTokens } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { TokenDialog } from './TokenDialog'
import { factsOf, tokensOf, type TokenRow } from './tokens'

const FIRST = 8

/** Your tokens that reach this project and no other: for CI, scripts and agents. */
export function AccessSection({ projectId }: { projectId: string }) {
  const { data, error, refetch } = useTokens()
  const failure = useFailure({ data, error })
  // How near each end is, measured once rather than on every render.
  const [now] = useState(() => Date.now())
  const [all, setAll] = useState(false)
  const [fresh, markFresh] = useFresh(2400)
  const making = useDialog()
  const revoking = useDialog<TokenRow>()
  const revoke = useRevokeToken()
  if (failure) return <PageError error={failure} onRetry={() => refetch()} />
  if (!data) return <SkeletonRows rows={3} />

  const rows = tokensOf(data, projectId, now)
  const live = rows.filter((t) => t.state !== 'expired')
  const first = live.length <= FIRST + 1 ? live : live.slice(0, FIRST)
  const shown = all ? rows : first
  const hidden = rows.length - shown.length
  return (
    <Group>
      {shown.map((t) => (
        <div key={t.id} style={{ viewTransitionName: `token-${t.id}` }} className={cn(fresh === t.id && 'animate-row-fresh')}>
          <Row
            title={t.name}
            note={t.state === 'soon' && `Stops working ${relativeTime(t.expiresAt)}`}
            tone="warning"
            value={
              t.state === 'expired' ? (
                <span title={`Expired ${absoluteTime(t.expiresAt)}`}>Expired</span>
              ) : t.lastUsedAt ? (
                <span title={absoluteTime(t.lastUsedAt)}>
                  {/* On a phone the room is for the names. */}
                  <span className="max-sm:sr-only">Used </span>
                  {relativeTime(t.lastUsedAt)}
                </span>
              ) : (
                'Not used yet'
              )
            }
            menuLabel={`More for ${t.name}`}
            menu={
              <>
                <MenuFacts>{factsOf(t)}</MenuFacts>
                {t.state === 'expired' ? (
                  <MenuItem icon={<X />} onSelect={() => revoke.mutate(t.id)}>
                    Remove
                  </MenuItem>
                ) : (
                  <MenuItem danger icon={<Trash2 />} onSelect={() => revoking.show(t)}>
                    Revoke…
                  </MenuItem>
                )}
              </>
            }
          />
        </div>
      ))}
      {hidden > 0 && (
        <ActionRow icon={<ChevronDown />} onPress={() => setAll(true)}>{first.length === live.length ? `Show ${hidden} Expired` : `Show ${hidden} More`}</ActionRow>
      )}
      <ActionRow icon={<Plus />} onPress={() => making.show()}>
        Create Token
      </ActionRow>
      <TokenDialog key={making.key} projectId={projectId} open={making.open} onClose={making.close} onMade={markFresh} />
      <ConfirmDialog
        open={revoking.open}
        onOpenChange={(o) => !o && revoking.close()}
        title={`Revoke ${revoking.item?.name}?`}
        description="Whatever uses it loses access at once."
        confirmLabel="Revoke"
        danger
        loading={revoke.isPending}
        onConfirm={() => revoking.item && revoke.mutate(revoking.item.id, { onSuccess: revoking.close })}
      />
    </Group>
  )
}

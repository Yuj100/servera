import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, KeyRound, LogOut, Plus, SquareTerminal, Trash2, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ActionRow, Group, Row } from '@/components/Pane'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem } from '@/components/ui/Menu'
import { TokenDialog } from '@/features/project/settings/TokenDialog'
import { noteOf } from '@/features/project/settings/tokens'
import { MenuFacts } from '@/features/settings/MenuFacts'
import { Whole } from '@/features/settings/Whole'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { absoluteTime, relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, useProjects } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import type { APIToken } from '@/lib/types'
import { AgentMark } from './AgentMark'
import { factsOf, keysOf, type Key } from './keys'
import { Lead } from './Lead'
import { useAskFirst } from './useAskFirst'

const FIRST = 8

/** Everything that signs in without a person: agents, computers with the CLI, and tokens. Its children stand where another is made. */
export function KeyList({ tokens, arrived, children }: { tokens: APIToken[]; arrived?: string; children: ReactNode }) {
  const qc = useQueryClient()
  const projects = useProjects()
  const projectName = (id: string) => projects.data?.find((p) => p.id === id)?.name ?? 'a deleted project'
  // How near each end is, measured once rather than on every render.
  const [now] = useState(() => Date.now())
  const [all, setAll] = useState(false)
  const creating = useDialog()
  const ending = useDialog<Key>()
  const asked = ending.item
  const [made, markMade] = useFresh(2400)
  const askFirst = useAskFirst()

  const end = useMutation({
    mutationFn: async (k: Key) => {
      for (const t of k.tokens) await api.deleteToken(t.id)
    },
    onSuccess: (_r, k) => {
      ending.close()
      withViewTransition(() => qc.setQueryData<APIToken[]>(keys.tokens, (list) => list?.filter((t) => !k.tokens.some((x) => x.id === t.id))))
    },
    onSettled: () => qc.invalidateQueries({ queryKey: keys.tokens }),
  })

  const rows = keysOf(tokens, now)
  const live = rows.filter((k) => k.state !== 'expired')
  const first = live.length <= FIRST + 1 ? live : live.slice(0, FIRST)
  const shown = all ? rows : first
  const hidden = rows.length - shown.length
  // The page waits with as many the next time.
  useRowsLastTime('keys', shown.length + Number(hidden > 0) + 2)
  const isNew = (k: Key) => k.tokens.some((t) => t.id === arrived || t.id === made)
  return (
    <Group>
      {shown.map((k) => (
        <div key={k.id} style={{ viewTransitionName: `key-${k.id}` }} className={cn(isNew(k) && 'animate-row-fresh')}>
          <Row
            lead={<Lead>{k.agent ? <AgentMark id={k.agent} /> : k.signIn ? <SquareTerminal /> : <KeyRound />}</Lead>}
            title={<Whole>{k.name}</Whole>}
            note={noteOf(k)}
            tone={k.state === 'soon' ? 'warning' : undefined}
            value={
              k.state === 'expired' ? (
                <span title={`Expired ${absoluteTime(k.expiresAt)}`}>Expired</span>
              ) : k.lastUsed ? (
                <span title={absoluteTime(k.lastUsed)}>
                  {/* On a phone the room is for the names. */}
                  <span className="max-sm:sr-only">Used </span>
                  {relativeTime(k.lastUsed)}
                </span>
              ) : (
                'Not used yet'
              )
            }
            menuLabel={`More for ${k.name}`}
            menu={
              <>
                <MenuFacts>{factsOf(k, projectName)}</MenuFacts>
                {k.state === 'expired' ? (
                  <MenuItem icon={<X />} onSelect={() => end.mutate(k)}>
                    Remove
                  </MenuItem>
                ) : (
                  <>
                    {k.tokens.some((t) => t.role !== 'viewer') && askFirst.item(k.name, k.tokens)}
                    {k.signIn ? (
                      <MenuItem icon={<LogOut />} onSelect={() => ending.show(k)}>
                        Sign Out…
                      </MenuItem>
                    ) : (
                      <MenuItem danger icon={<Trash2 />} onSelect={() => ending.show(k)}>
                        Revoke…
                      </MenuItem>
                    )}
                  </>
                )}
              </>
            }
          />
        </div>
      ))}
      {hidden > 0 && (
        <ActionRow
          icon={
            <Lead>
              <ChevronDown />
            </Lead>
          }
          onPress={() => setAll(true)}
        >
          {first.length === live.length ? `Show ${hidden} Expired` : `Show ${hidden} More`}
        </ActionRow>
      )}
      {children}
      <ActionRow
        icon={
          <Lead>
            <Plus />
          </Lead>
        }
        onPress={() => creating.show()}
      >
        Create Token
      </ActionRow>
      {askFirst.question}
      <TokenDialog key={creating.key} open={creating.open} onClose={creating.close} onMade={markMade} />
      <ConfirmDialog
        open={ending.open}
        onOpenChange={(o) => !o && ending.close()}
        title={asked?.signIn ? `Sign Out ${asked.name}?` : `Revoke ${asked?.name}?`}
        description={asked?.signIn ? 'It loses access until it signs in again.' : 'Whatever uses it loses access at once.'}
        confirmLabel={asked?.signIn ? 'Sign Out' : 'Revoke'}
        danger={!asked?.signIn}
        loading={end.isPending}
        onConfirm={() => asked && end.mutate(asked)}
      />
    </Group>
  )
}

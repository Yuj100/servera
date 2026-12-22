import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, KeyRound, LogOut, Plus, SquareTerminal, Trash2, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ActionRow, EmptyRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem } from '@/components/ui/Menu'
import { MenuFacts } from '@/features/settings/MenuFacts'
import { useKept } from '@/features/settings/useKept'
import { Whole } from '@/features/settings/Whole'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, useProjects } from '@/lib/queries'
import type { APIToken } from '@/lib/types'
import { AgentMark } from './AgentMark'
import { CreateTokenDialog } from './CreateTokenDialog'
import { factsOf, keysOf, type Key } from './keys'

const FIRST = 8

/** Everything that signs in without a person: agents, computers with the CLI, and tokens. */
export function KeyList({ tokens, arrived }: { tokens: APIToken[]; arrived?: string }) {
  const qc = useQueryClient()
  const projects = useProjects()
  const projectName = (id: string) => projects.data?.find((p) => p.id === id)?.name ?? 'a deleted project'
  // How near each end is, measured once rather than on every render.
  const [now] = useState(() => Date.now())
  const [all, setAll] = useState(false)
  const [creating, setCreating] = useState(false)
  const [ending, setEnding] = useState<Key>()
  const asked = useKept(ending)
  const [made, markMade] = useFresh(2400)

  const end = useMutation({
    mutationFn: async (k: Key) => {
      for (const t of k.tokens) await api.deleteToken(t.id)
    },
    onSuccess: (_r, k) => {
      setEnding(undefined)
      withViewTransition(() => qc.setQueryData<APIToken[]>(keys.tokens, (list) => list?.filter((t) => !k.tokens.some((x) => x.id === t.id))))
    },
    onSettled: () => qc.invalidateQueries({ queryKey: keys.tokens }),
  })

  const rows = keysOf(tokens, now)
  const live = rows.filter((k) => k.state !== 'expired')
  const first = live.length <= FIRST + 1 ? live : live.slice(0, FIRST)
  const shown = all ? rows : first
  const hidden = rows.length - shown.length
  const isNew = (k: Key) => k.tokens.some((t) => t.id === arrived || t.id === made)
  return (
    <Group>
      {rows.length === 0 ? (
        <EmptyRow
          action={
            <Button size="sm" onClick={() => setCreating(true)}>
              Create Token
            </Button>
          }
        >
          No agent or token yet
        </EmptyRow>
      ) : (
        <>
          {shown.map((k) => (
            <div key={k.id} style={{ viewTransitionName: `key-${k.id}` }} className={cn(isNew(k) && 'animate-row-fresh')}>
              <Row
                lead={<Lead>{k.agent ? <AgentMark id={k.agent} /> : k.signIn ? <SquareTerminal /> : <KeyRound />}</Lead>}
                title={<Whole>{k.name}</Whole>}
                note={k.state === 'soon' && `Stops working ${relativeTime(k.expiresAt!)}`}
                tone="warning"
                value={
                  k.state === 'expired' ? (
                    <span title={`Expired ${absoluteTime(k.expiresAt)}`}>Expired</span>
                  ) : k.lastUsed ? (
                    <span title={`Last used ${absoluteTime(k.lastUsed)}`}>{relativeTime(k.lastUsed)}</span>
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
                    ) : k.signIn ? (
                      <MenuItem icon={<LogOut />} onSelect={() => setEnding(k)}>
                        Sign Out…
                      </MenuItem>
                    ) : (
                      <MenuItem danger icon={<Trash2 />} onSelect={() => setEnding(k)}>
                        Revoke…
                      </MenuItem>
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
          <ActionRow
            icon={
              <Lead>
                <Plus />
              </Lead>
            }
            onPress={() => setCreating(true)}
          >
            Create Token
          </ActionRow>
        </>
      )}
      <CreateTokenDialog open={creating} onOpenChange={setCreating} onMade={markMade} />
      <ConfirmDialog
        open={ending !== undefined}
        onOpenChange={(o) => !o && setEnding(undefined)}
        title={asked?.signIn ? `Sign Out ${asked.name}?` : `Revoke ${asked?.name}?`}
        description={asked?.signIn ? 'It loses access until it signs in again.' : 'Whatever uses it loses access at once.'}
        confirmLabel={asked?.signIn ? 'Sign Out' : 'Revoke'}
        danger={!asked?.signIn}
        loading={end.isPending}
        onConfirm={() => ending && end.mutate(ending)}
      />
    </Group>
  )
}

/** What stands before a name (an agent's own mark, the terminal of a computer, a key), in one width. */
function Lead({ children }: { children: ReactNode }) {
  return (
    <span aria-hidden className="flex w-6 shrink-0 justify-center text-fg-muted [&>svg]:size-5">
      {children}
    </span>
  )
}

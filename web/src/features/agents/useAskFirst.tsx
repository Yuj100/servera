import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Hand } from 'lucide-react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import { keys } from '@/lib/queries'
import type { APIToken } from '@/lib/types'

/**
 * Whether tokens wait for a yes before they lose data or open it to strangers (ADR 0108): the item for
 * a row's menu, and the question before they no longer do. A row stands for more than one token when a
 * computer signed in more than once.
 */
export function useAskFirst() {
  const qc = useQueryClient()
  const stopping = useDialog<{ name: string; tokens: APIToken[] }>()
  const change = useMutation({
    mutationFn: async ({ tokens, asks }: { tokens: APIToken[]; asks: boolean }) => {
      for (const t of tokens) {
        const now = await api.updateToken(t.id, { asks })
        qc.setQueryData<APIToken[]>(keys.tokens, (list) => list?.map((x) => (x.id === now.id ? now : x)))
      }
    },
    onSuccess: stopping.close,
    onSettled: () => qc.invalidateQueries({ queryKey: keys.tokens }),
  })
  const asked = stopping.item
  return {
    item: (name: string, tokens: APIToken[]) =>
      tokens.every((t) => t.asks) ? (
        <MenuItem icon={<Hand />} onSelect={() => stopping.show({ name, tokens })}>
          Stop Asking…
        </MenuItem>
      ) : (
        <MenuItem icon={<Hand />} onSelect={() => change.mutate({ tokens, asks: true })}>
          Ask First
        </MenuItem>
      ),
    question: (
      <ConfirmDialog
        open={stopping.open}
        onOpenChange={(o) => !o && stopping.close()}
        title={`Stop Asking for ${asked?.name}?`}
        description="It can then delete databases and their backups, write over data and open a database to the internet without your yes."
        confirmLabel="Stop Asking"
        loading={change.isPending}
        onConfirm={() => asked && change.mutate({ tokens: asked.tokens, asks: false })}
      />
    ),
  }
}

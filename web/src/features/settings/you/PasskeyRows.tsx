import { useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, Row } from '@/components/Pane'
import { Unread } from '@/components/Unread'
import { Button } from '@/components/ui/Button'
import { MenuItem } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { absoluteTime, relativeTime } from '@/lib/format'
import { useFresh } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Passkey } from '@/lib/types'
import { MenuFacts } from '../MenuFacts'
import { AddPasskeyDialog, RemovePasskeyDialog, RenamePasskeyDialog } from './PasskeyDialogs'
import { usePasskeys } from './usePasskeys'

type Asking = { what: 'add' } | { what: 'rename' | 'remove'; key: Passkey }

/**
 * The account's passkeys (ADR 0111): one row with how many, which opens to them. Where there are none and
 * none can be made, as at a bare IP address, there is no row.
 */
export function PasskeyRows() {
  const qc = useQueryClient()
  const { failure, canAdd, list, refetch } = usePasskeys()
  const [open, setOpen] = useState(false)
  const asking = useDialog<Asking>()
  const [fresh, markFresh] = useFresh(2400)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.passkeys })
    // The browsers that a removed one had signed in are gone, and one passkey is a second step.
    void qc.invalidateQueries({ queryKey: keys.accountSecurity })
    void qc.invalidateQueries({ queryKey: keys.needs })
  }
  if (failure) return <Unread title="Passkeys" error={failure} onRetry={refetch} />
  if (!list.length && !canAdd) return null

  const usable = list.filter((k) => k.usable).length
  const { item } = asking
  return (
    <>
      {list.length === 0 ? (
        <Row title="Passkeys">
          <Button size="sm" aria-label="Add a Passkey" onClick={() => asking.show({ what: 'add' })}>
            Add
          </Button>
        </Row>
      ) : (
        <Row title="Passkeys" value={usable === list.length ? list.length : `${usable} of ${list.length} work here`} open={open} onPress={() => setOpen(!open)} />
      )}
      {open && list.length > 0 && (
        <div className="animate-expand divide-y divide-border">
          {list.map((k) => (
            <Row
              key={k.id}
              className={cn('pl-9', fresh === k.id && 'animate-row-fresh')}
              title={k.name}
              note={k.usable ? undefined : `Made at ${k.host}. It does not work here.`}
              value={k.lastUsedAt ? <span title={`Last used ${absoluteTime(k.lastUsedAt)}`}>{relativeTime(k.lastUsedAt)}</span> : 'Not used yet'}
              menuLabel={`More for ${k.name}`}
              menu={
                <>
                  <MenuFacts>{[`Added ${relativeTime(k.createdAt)}`, k.usable && `For ${k.host}`]}</MenuFacts>
                  <MenuItem icon={<Pencil />} onSelect={() => asking.show({ what: 'rename', key: k })}>
                    Rename…
                  </MenuItem>
                  <MenuItem icon={<Trash2 />} danger onSelect={() => asking.show({ what: 'remove', key: k })}>
                    Remove…
                  </MenuItem>
                </>
              }
            />
          ))}
          {canAdd && (
            <div className="[&>button]:pl-9">
              <ActionRow icon={<Plus />} onPress={() => asking.show({ what: 'add' })}>
                Add a Passkey
              </ActionRow>
            </div>
          )}
        </div>
      )}

      {item?.what === 'add' && (
        <AddPasskeyDialog
          key={asking.key}
          open={asking.open}
          onClose={asking.close}
          onAdded={(k) => {
            setOpen(true)
            markFresh(k.id)
            refresh()
          }}
        />
      )}
      {item?.what === 'rename' && <RenamePasskeyDialog key={asking.key} passkey={item.key} open={asking.open} onClose={asking.close} onRenamed={markFresh} />}
      {item?.what === 'remove' && <RemovePasskeyDialog key={asking.key} passkey={item.key} open={asking.open} onClose={asking.close} onRemoved={refresh} />}
    </>
  )
}

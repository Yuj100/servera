import { useQuery } from '@tanstack/react-query'
import { Clock, Copy, Ellipsis, Maximize2, Trash2 } from 'lucide-react'
import { lazy, Suspense, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api, ApiError } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { pluralize } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { keys } from '@/lib/queries'
import type { RedisKeyDetail } from '@/lib/types'
import { naturalWidth } from './columns'
import { Over } from './DataFrame'
import { DataGrid } from './DataGrid'
import { compactJSON, parseJSON, prettyJSON, rewriteJSON } from './format'
import { spanOf, type GridHandle, type Spot } from './grid'
import { JsonTree } from './JsonTree'
import { LoadingLines } from './Loading'
import { ExpiryDialog } from './RedisDialogs'
import { refusal } from './problem'
import { addressHex, bytesWord, keyFacts, keyTable } from './redisKeys'
import { Refused } from './Refused'
import { RowPage } from './RowPage'
import { toJSON, toSheet } from './rowView'
import { useWriteKey } from './useWriteKey'

const Editor = lazy(() => import('./Editor'))

/** One key: what it is in a line, and all it holds, each type in the shape it has. */
export function RedisKeyView({ of, address, canEdit, narrow, onGone }: { of: { serviceId: string; envId: string }; address: string; canEdit: boolean; narrow: boolean; onGone: () => void }) {
  const { serviceId, envId } = of
  const hex = addressHex(address)
  const detail = useQuery({
    queryKey: keys.redisKey(serviceId, envId, hex),
    queryFn: () => api.dbKey(serviceId, envId, hex),
    retry: (n, e) => n < 2 && !(e instanceof ApiError && e.status === 404),
  })
  const d = detail.data
  const text = d?.value?.kind === 'text' ? (d.value.text ?? '') : undefined
  const written = text === undefined ? undefined : (prettyJSON(text) ?? text)
  // What was begun is still there after a look at another key.
  const [draft, setDraft] = useKept<string | undefined>(`value:${serviceId}:${envId}:${hex}`, undefined)
  const [asking, setAsking] = useState<'delete' | 'expiry' | 'discard'>()
  const write = useWriteKey(serviceId, envId)
  const editing = draft !== undefined && text !== undefined
  // Of JSON only the space may have changed: that is no change.
  const changed = editing && draft !== written && !(written !== text && compactJSON(draft) === compactJSON(text))
  const save = () => {
    if (!editing || write.isPending) return
    if (!changed) return setDraft(undefined)
    write.mutate(
      { op: 'set', key: hex, value: rewriteJSON(text, draft) },
      {
        onSuccess: () => {
          toast.success('Value saved')
          setDraft(undefined)
        },
      },
    )
  }

  const stop = () => {
    write.reset()
    setDraft(undefined)
  }

  if (detail.isError && !d) {
    const gone = detail.error instanceof ApiError && detail.error.status === 404
    return gone ? <EmptyState className="h-full" title="This key is gone" /> : <PageError className="h-full" title="The key could not be read" message={refusal(detail.error)} onRetry={() => void detail.refetch()} />
  }
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-10 shrink-0 items-center gap-2 pr-5 pl-12 max-md:pl-5">
        {!narrow && (
          <h2 title={address} className="min-w-0 truncate font-mono text-body font-medium">
            {address}
          </h2>
        )}
        {d && <p className="min-w-0 truncate text-caption text-fg-muted animate-fade-in md:ml-2 md:max-w-[60%] md:shrink-0">{keyFacts(d)}</p>}
        <span className="flex-1" />
        {d &&
          (editing ? (
            <>
              <Button size="sm" onClick={stop}>
                Cancel
              </Button>
              <Button size="sm" variant="primary" loading={write.isPending} onClick={save}>
                Save
              </Button>
            </>
          ) : (
            <>
              {text !== undefined && !d.partial && <CopyButton value={text} label="Copy Value" />}
              {canEdit && text !== undefined && !d.partial && (
                <Button size="sm" onClick={() => setDraft(written)}>
                  Edit
                </Button>
              )}
              <MenuRoot>
                <MenuTrigger asChild>
                  <IconButton size="sm" label="More" tooltip={false}>
                    <Ellipsis className="size-[18px]" />
                  </IconButton>
                </MenuTrigger>
                <MenuContent align="end">
                  <MenuItem icon={<Copy />} onSelect={() => void copyText(address, 'Key')}>
                    Copy Key
                  </MenuItem>
                  {canEdit && (
                    <>
                      <MenuItem icon={<Clock />} onSelect={() => setAsking('expiry')}>
                        Set Expiry…
                      </MenuItem>
                      <MenuSeparator />
                      <MenuItem icon={<Trash2 />} danger onSelect={() => setAsking('delete')}>
                        Delete…
                      </MenuItem>
                    </>
                  )}
                </MenuContent>
              </MenuRoot>
            </>
          ))}
      </div>
      {write.isError && editing && <Refused error={write.error} className="px-12 pb-2 max-md:px-5" />}
      <div className="min-h-0 flex-1">
        {!d ? (
          <div className="px-12 pt-2 max-md:px-5">
            <LoadingLines />
          </div>
        ) : editing ? (
          <Suspense>
            <Editor className="[--editor-pad:48px] max-md:[--editor-pad:20px]" label="Value" language={prettyJSON(draft) ? 'json' : 'text'} start={draft} fill onChange={setDraft} onSave={save} onRun={save} onEscape={() => (changed ? setAsking('discard') : stop())} />
          </Suspense>
        ) : d.type === 'string' ? (
          <StringValue d={d} />
        ) : (
          <Collection d={d} address={address} />
        )}
      </div>
      {d && (
        <>
          <ExpiryDialog open={asking === 'expiry'} onOpenChange={(o) => setAsking(o ? 'expiry' : undefined)} serviceId={serviceId} envId={envId} hex={hex} ttl={d.ttl} />
          <ConfirmDialog
            open={asking === 'discard'}
            onOpenChange={() => setAsking(undefined)}
            title="Discard what you wrote?"
            confirmLabel="Discard"
            danger
            onConfirm={() => {
              setAsking(undefined)
              stop()
            }}
          />
          <ConfirmDialog
            open={asking === 'delete'}
            onOpenChange={() => {
              setAsking(undefined)
              write.reset()
            }}
            title={`Delete ${address}?`}
            description="Only a backup brings it back."
            confirmLabel="Delete"
            danger
            loading={write.isPending}
            onConfirm={() =>
              write.mutate(
                { op: 'delete', key: hex },
                {
                  onSuccess: () => {
                    toast.success(`${address} deleted`)
                    setAsking(undefined)
                    onGone()
                  },
                },
              )
            }
          >
            {write.isError && <Refused error={write.error} />}
          </ConfirmDialog>
        </>
      )}
    </div>
  )
}

function StringValue({ d }: { d: RedisKeyDetail }) {
  const v = d.value
  const text = v?.text
  const json = useMemo(() => (text ? parseJSON(text) : undefined), [text])
  return (
    <div className="h-full overflow-auto px-12 pt-2 pb-(--foot) max-md:px-5">
      {v?.kind === 'image' && v.base64 ? (
        <span className="flex flex-col items-start gap-2">
          <img src={`data:${v.mime};base64,${v.base64}`} alt="" className="max-h-[60vh] max-w-full rounded-control" />
          <span className="text-micro text-fg-subtle italic">{bytesWord(v)}</span>
        </span>
      ) : text === undefined ? (
        <span className="text-micro text-fg-subtle italic">{v && bytesWord(v)}</span>
      ) : json !== undefined ? (
        <JsonTree value={json} />
      ) : text === '' ? (
        <span className="text-micro text-fg-subtle italic">empty</span>
      ) : (
        <pre className="font-mono text-caption leading-relaxed break-words whitespace-pre-wrap">{text}</pre>
      )}
    </div>
  )
}

/** Fields, items, members or entries, in the grid the tables have. */
function Collection({ d, address }: { d: RedisKeyDetail; address: string }) {
  const grid = useRef<GridHandle>(null)
  const [reading, setReading] = useState<number | null>(null)
  const { columns, rows, natural } = useMemo(() => {
    const t = keyTable(d)
    return { ...t, natural: t.columns.map((c, i) => naturalWidth(c.name, undefined, t.rows.slice(0, 200).map((r) => r.cells[i] ?? r.blank?.[i]))) }
  }, [d])
  const copy = (spot: Spot) => {
    if (spot.to !== undefined) {
      const [from, to] = spanOf(spot)
      const some = rows.slice(from, to + 1)
      return void copyText(toSheet(columns.map((c) => c.name), some.map((r) => r.cells)), pluralize(some.length, 'row'))
    }
    const v = rows[spot.row]?.cells[spot.col]
    if (v) void copyText(v, 'Value')
  }
  const row = reading === null ? undefined : rows[reading]
  const items = (spot: Spot) => (
    <>
      <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
        {spot.to === undefined ? 'Copy Value' : `Copy ${pluralize(spanOf(spot)[1] - spanOf(spot)[0] + 1, 'Row')}`}
      </MenuItem>
      {spot.to === undefined && (
        <MenuItem icon={<Maximize2 />} onSelect={() => setReading(spot.row)}>
          Open Row
        </MenuItem>
      )}
    </>
  )
  return (
    <>
      <DataGrid ref={grid} label={address} columns={columns} natural={natural} count={rows.length} rowAt={(i) => rows[i]} menu={items} onOpen={setReading} onCopy={copy} empty={<EmptyState title="Nothing in it" />} />
      {reading !== null && (
        <Over>
          <RowPage
            title={
              <>
                <span className="font-mono text-body font-normal text-fg-muted">{address}</span> {row?.cells[0]}
              </>
            }
            columns={columns}
            row={row}
            onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < rows.length - 1 ? () => setReading(reading + 1) : undefined }}
            menu={
              row && (
                <MenuItem icon={<Copy />} onSelect={() => void copyText(toJSON(columns, row.cells), 'Row')}>
                  Copy as JSON
                </MenuItem>
              )
            }
            onClose={() => {
              setReading(null)
              grid.current?.select({ row: reading, col: 0 })
            }}
          />
        </Over>
      )}
    </>
  )
}

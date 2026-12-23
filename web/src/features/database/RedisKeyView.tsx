import { useQuery } from '@tanstack/react-query'
import { Clock, Copy, Ellipsis, Trash2 } from 'lucide-react'
import { lazy, Suspense, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Code } from '@/components/code/Code'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { Done } from '@/components/ui/DoneButton'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api, ApiError } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { absoluteTime } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { RedisKeyDetail } from '@/lib/types'
import { NONE } from './edits'
import { compactJSON, parseJSON, prettyJSON, rewriteJSON } from './format'
import type { HeldEdits } from './held'
import { JsonTree } from './JsonTree'
import { LoadingLines } from './Loading'
import { ExpiryDialog } from './RedisDialogs'
import { refusal } from './problem'
import { RedisCollection } from './RedisCollection'
import { collectionId, shapeOf } from './redisEdits'
import { addressHex, bytesWord, goesAt, keyFacts } from './redisKeys'
import { Refused } from './Refused'
import { useWriteKey } from './useWriteKey'

const Editor = lazy(() => import('./Editor'))

/** One key: what it is in a line, and all it holds, each type in the shape it has. */
export function RedisKeyView({ of, address, held, canEdit, narrow, onDeleted }: { of: { serviceId: string; envId: string }; address: string; held: HeldEdits; canEdit: boolean; narrow: boolean; onDeleted: () => void }) {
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
  const collection = useRef<{ add: () => void }>(null)
  const part = d && shapeOf(d.type)?.part
  const goes = d && goesAt(d.ttl, detail.dataUpdatedAt)
  const write = useWriteKey(serviceId, envId)
  const editButton = useRef<HTMLButtonElement>(null)
  const [saved, flashSaved] = useFlash()
  const editing = draft !== undefined && text !== undefined
  // Of JSON only the space may have changed: that is no change.
  const changed = editing && draft !== written && !(written !== text && compactJSON(draft) === compactJSON(text))
  const save = () => {
    if (!editing || write.isPending) return
    if (!changed) return stop()
    write.mutate(
      { op: 'set', key: hex, value: rewriteJSON(text, draft) },
      {
        onSuccess: () => {
          flashSaved()
          stop()
        },
      },
    )
  }

  const stop = () => {
    write.reset()
    setDraft(undefined)
    // The keyboard goes back to where it came from.
    setTimeout(() => editButton.current?.focus())
  }

  const gone = detail.error instanceof ApiError && detail.error.status === 404
  if (detail.isError && (gone ? !editing && asking !== 'delete' : !d)) {
    return gone ? <EmptyState className="h-full" title="This key is gone" /> : <PageError className="h-full" title="The key could not be read" error={detail.error} message={refusal(detail.error)} onRetry={() => void detail.refetch()} />
  }
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-10 shrink-0 items-center gap-2 pr-5 pl-12 max-md:pl-5">
        {!narrow && (
          <h2 title={address} className="min-w-0 truncate font-mono text-body font-medium">
            {address}
          </h2>
        )}
        {d && (
          <p title={goes && `Expires ${absoluteTime(goes)}`} className="min-w-0 truncate text-caption text-fg-muted animate-fade-in md:ml-2 md:max-w-[60%] md:shrink-0">
            {keyFacts(d)}
          </p>
        )}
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
              {saved && <Done>Saved</Done>}
              {text !== undefined && !d.partial && <CopyButton value={text} label="Copy Value" />}
              {canEdit && text !== undefined && !d.partial && (
                <Button ref={editButton} size="sm" onClick={() => setDraft(written)}>
                  Edit
                </Button>
              )}
              {canEdit && part && (
                <Button size="sm" onClick={() => collection.current?.add()}>
                  Add {part}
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
            <Editor className="[--editor-pad:48px] max-md:[--editor-pad:20px] [&_.cm-content]:pt-2!" label="Value" language={prettyJSON(draft) ? 'json' : 'text'} start={draft} caret={draft.includes('\n') ? 0 : undefined} fill onChange={setDraft} onSave={save} onRun={save} onEscape={() => (changed ? setAsking('discard') : stop())} />
          </Suspense>
        ) : d.type === 'string' ? (
          <StringValue d={d} />
        ) : (
          <RedisCollection ref={collection} d={d} hex={hex} address={address} held={held} canEdit={canEdit} narrow={narrow} />
        )}
      </div>
      {d && (
        <>
          <ExpiryDialog open={asking === 'expiry'} onOpenChange={(o) => setAsking(o ? 'expiry' : undefined)} serviceId={serviceId} envId={envId} hex={hex} ttl={d.ttl} />
          <ConfirmDialog
            open={asking === 'discard'}
            onOpenChange={() => setAsking(undefined)}
            title="Discard What You Wrote?"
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
                    held.change(collectionId(d.type, hex), () => NONE)
                    toast.success(`${address} deleted`)
                    setAsking(undefined)
                    onDeleted()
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
        <pre className="font-mono text-body leading-[1.6] break-words whitespace-pre-wrap"><Code lang="value">{text}</Code></pre>
      )}
    </div>
  )
}

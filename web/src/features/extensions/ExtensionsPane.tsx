import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, Dot, EmptyRow, Group, Groups, Row, ShowMore } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { PageError } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import type { Extension } from '@/lib/extensions'
import { keys, useExtensions } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import { useFailure } from '@/lib/useFailure'
import { StandingMark } from './Standing'
import { previewQuery } from './preview'
import { toneOf } from './view/screen'
import { pageLink } from './view/ways'

const FIRST = 12

/** How it is, in a word. That it runs is what the green dot says too, so an update takes that place. */
const wordOf = (x: Extension) => [(x.tone !== 'success' || !x.update) && x.label, x.update && 'Update'].filter(Boolean).join(' · ')

/** Settings → Extensions (ADR 0129): what is installed, what Servera has reviewed, and the way to any other. */
export function ExtensionsPane() {
  const q = useExtensions()
  // Without the list of reviewed ones the page is still what is installed.
  const catalog = useQuery({ queryKey: keys.extensionCatalog, queryFn: api.extensionCatalog, staleTime: 60_000 })
  const failure = useFailure(q)
  const navigate = useNavigate()
  const asking = useDialog()
  const [all, setAll] = useState(false)
  const ready = !!q.data && !catalog.isPending
  const lastTime = useRowsLastTime('extensions', ready ? q.data.length + 1 : undefined, 2)
  if (failure) return <PageError error={failure} onRetry={() => q.refetch()} />
  if (!ready) return <SkeletonRows rows={lastTime} />
  const installed = [...q.data].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  const shown = all ? installed : installed.slice(0, FIRST)
  // A name is taken once: one that is here in development, or from elsewhere, keeps the reviewed one out.
  const here = new Set(installed.map((x) => x.name.toLowerCase()))
  const offered = (catalog.data ?? []).filter((c) => !c.installed && !here.has(c.name.toLowerCase()))
  return (
    <>
      <Groups>
        {installed.length > 0 && (
          <Group title={offered.length > 0 ? 'Installed' : undefined}>
            {shown.map((x) => (
              <Row
                key={x.id}
                lead={<Dot tone={toneOf(x.tone)} className={x.busy ? 'animate-pulse-dot' : undefined} />}
                title={
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="min-w-0 truncate">{x.name}</span>
                    {!x.standing.reviewed && <StandingMark reviewed={false} label className="size-4.5" />}
                  </span>
                }
                value={wordOf(x)}
                to={pageLink(x.id, 'home')}
              />
            ))}
            <ShowMore left={installed.length - shown.length} onPress={() => setAll(true)} />
          </Group>
        )}
        {offered.length > 0 && (
          <Group
            title={
              <span className="flex items-center gap-2">
                <StandingMark reviewed className="size-5" />
                Reviewed by Servera
              </span>
            }
          >
            {offered.map((c) => (
              <Row key={c.id} title={c.name} note={c.about}>
                <Button size="sm" aria-label={`Install ${c.name}`} onClick={() => void navigate({ to: '/settings/extensions/install', search: { source: c.source } })}>
                  Install
                </Button>
              </Row>
            ))}
          </Group>
        )}
        <Group>
          {installed.length + offered.length === 0 && <EmptyRow>No extensions yet</EmptyRow>}
          <ActionRow icon={<Plus />} onPress={() => asking.show()}>
            Install from an Address…
          </ActionRow>
        </Group>
      </Groups>
      <AddressDialog key={asking.key} open={asking.open} onClose={asking.close} />
    </>
  )
}

const read = (qc: QueryClient, source: string) => qc.fetchQuery(previewQuery({ source }))

/** Where the file of an extension is. It is read before the page of it opens, so that a wrong address is said at the field. */
function AddressDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [address, setAddress] = useState('')
  const [reading, setReading] = useState(false)
  const [error, setError] = useState<string>()
  const send = async () => {
    const source = address.trim()
    setReading(true)
    setError(undefined)
    try {
      await read(qc, source)
      onClose()
      void navigate({ to: '/settings/extensions/install', search: { source } })
    } catch (e) {
      setError(errorMessage(e))
    }
    setReading(false)
  }
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Install from an Address">
        <Form className="flex flex-col gap-5" onSend={() => void send()}>
          <Field label="Address" htmlFor="extension-address" error={error} wants={!address.trim() && 'Enter an address'}>
            <Input
              id="extension-address"
              value={address}
              placeholder="https://github.com/someone/night-lamp"
              inputMode="url"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              onChange={(e) => {
                setAddress(e.target.value)
                setError(undefined)
              }}
            />
          </Field>
          <DialogFooter>
            <DialogCancel onClick={onClose} />
            <Button type="submit" variant="primary" loading={reading}>
              Continue
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </DialogRoot>
  )
}

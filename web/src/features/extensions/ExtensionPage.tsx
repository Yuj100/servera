import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Ellipsis, History, ScrollText, Settings2, Trash2, Undo2 } from 'lucide-react'
import { useEffect, useMemo, useRef } from 'react'
import { toast } from 'sonner'
import { extensionPageRoute, extensionRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { BackHeader, EmptyRow, Group, Row } from '@/components/Pane'
import { StateLine } from '@/components/StateLine'
import { LeaveIcon } from '@/components/ui/acts'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { MenuLink } from '@/components/ui/MenuLink'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { InstallationSettings } from '@/features/settings/InstallationSettings'
import { useEscapeTo } from '@/features/settings/panes'
import { api, isApiError } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import { FIRST_PAGE, type Extension } from '@/lib/extensions'
import { absoluteTime, relativeTime } from '@/lib/format'
import { keys, useIsAdmin } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { useNow } from '@/lib/useNow'
import { projectAddress } from '../search/lines'
import { GoBackDialog, RemoveAnywayDialog, RemoveDialog } from './LifeDialogs'
import { leavingWords } from './settings'
import { SettingsDialog } from './SettingsDialog'
import { Standing, StandingMark } from './Standing'
import { UpdateDialog } from './UpdateDialog'
import { usePresses } from './usePresses'
import { ScreenView } from './view/ScreenView'
import { screenOf, toneOf } from './view/screen'
import { pageLink } from './view/ways'

const LIST = { to: '/settings/$pane', params: { pane: 'extensions' } } as const

export const ExtensionFirstPage = () => <ExtensionPage id={extensionRoute.useParams().extensionId} page={FIRST_PAGE} />

export function ExtensionOtherPage() {
  const { extensionId, page } = extensionPageRoute.useParams()
  return <ExtensionPage id={extensionId} page={page} />
}

/** A page that an extension sent (ADR 0129). Whose it is, and whether Servera has read its code, stands over it. */
function ExtensionPage({ id, page }: { id: string; page: string }) {
  const isAdmin = useIsAdmin()
  return (
    <InstallationSettings pane="extensions" page={`extensions/${id}/${page}`}>
      {isAdmin ? <Open id={id} page={page} /> : <NotYours who="administrators" />}
    </InstallationSettings>
  )
}

const gone = (e: unknown) => isApiError(e) && e.status === 404

function Open({ id, page }: { id: string; page: string }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const q = useQuery({
    queryKey: keys.extension(id),
    queryFn: () => api.extension(id),
    // The list has it already.
    placeholderData: () => qc.getQueryData<Extension[]>(keys.extensions)?.find((x) => x.id === id),
  })
  const left = q.data?.state === 'leaving' ? q.data.name : undefined
  const isGone = gone(q.error)
  // It went while somebody watched: there is nothing here any more. One that made nothing is gone at once.
  const here = q.isPlaceholderData || isGone ? undefined : q.data?.name
  const watched = useRef<string>(undefined)
  useEffect(() => {
    if (here) watched.current = here
    if (!isGone || !watched.current) return
    toast(`${watched.current} was removed`)
    watched.current = undefined
    void qc.invalidateQueries({ queryKey: keys.extensions, exact: true })
    void navigate({ ...LIST, replace: true })
  }, [here, isGone, qc, navigate])
  const failure = useFailure(q)
  if (isGone || failure || !q.data) {
    return (
      <>
        <h1 className="sr-only">Extension</h1>
        {isGone ? (
          <EmptyState title="This extension is not here any more" action={<Button onClick={() => void navigate(LIST)}>All Extensions</Button>} />
        ) : failure ? (
          <PageError error={failure} onRetry={() => q.refetch()} />
        ) : (
          <SkeletonRows rows={3} />
        )}
      </>
    )
  }
  return left ? <Leaving extension={q.data} /> : <Page extension={q.data} page={page} />
}

function Page({ extension: x, page }: { extension: Extension; page: string }) {
  const first = page === FIRST_PAGE
  const q = useQuery({ queryKey: keys.extensionPage(x.id, page), queryFn: () => api.extensionPage(x.id, page) })
  const failure = useFailure(q)
  const screen = useMemo(() => q.data && screenOf(q.data), [q.data])
  const presses = usePresses(x, page)
  const back = first ? LIST : pageLink(x.id, screen?.under ?? FIRST_PAGE)
  useEscapeTo(back)
  const isGone = gone(q.error)
  return (
    <>
      <BackHeader
        title={
          first ? (
            x.name
          ) : (
            <span className="flex min-w-0 items-center gap-2">
              <span className="min-w-0 truncate">{x.name}</span>
              <StandingMark reviewed={x.standing.reviewed} label className="size-4.5" />
            </span>
          )
        }
        to={back}
        action={first && <Everything extension={x} />}
      />
      {first && <Standing standing={x.standing} className="-mt-3 mb-6" />}
      {!x.answers && x.heardAt && <LastHeard at={x.heardAt} />}
      {isGone && first ? (
        // It has not sent one yet, as while it starts.
        <StateLine as="h2" tone={toneOf(x.tone)} busy={x.busy}>
          {x.label}
        </StateLine>
      ) : isGone ? (
        <EmptyState title="This page is not here any more" />
      ) : failure ? (
        <PageError error={failure} onRetry={() => q.refetch()} />
      ) : !screen ? (
        <SkeletonRows rows={4} />
      ) : (
        <ScreenView screen={screen} extension={x} presses={presses} />
      )}
    </>
  )
}

/** It does not answer: what is shown is the last it sent, and nothing can be pressed. */
function LastHeard({ at }: { at: string }) {
  const now = useNow(30_000)
  return (
    <p role="status" title={absoluteTime(at)} className="-mt-3 mb-6 text-body text-warning">
      Last heard from {relativeTime(at, now)}
    </p>
  )
}

/** What can be done with the extension itself. This menu is Servera's; what the extension offers stands on its page. */
function Everything({ extension: x }: { extension: Extension }) {
  const settings = useDialog()
  const update = useDialog()
  const back = useDialog()
  const remove = useDialog()
  const service = (tab: string) => x.projectId && x.serviceId && projectAddress(x.projectId, { env: x.environmentId ?? undefined, service: x.serviceId, tab })
  const [logs, deployments] = [service('logs'), service('deployments')]
  return (
    <div className="flex items-center gap-1">
      {x.update && (
        <Button size="sm" onClick={() => update.show()}>
          Update…
        </Button>
      )}
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label={`More for ${x.name}`} tooltip={false}>
            <Ellipsis className="size-5" />
          </IconButton>
        </MenuTrigger>
        <MenuContent align="end">
          <MenuItem icon={<Settings2 />} onSelect={settings.show}>
            Settings…
          </MenuItem>
          {logs && (
            <MenuLink icon={<ScrollText />} href={logs}>
              Logs
            </MenuLink>
          )}
          {deployments && (
            <MenuLink icon={<History />} href={deployments}>
              Deployments
            </MenuLink>
          )}
          {x.publicUrl && (
            <MenuLink icon={<LeaveIcon />} href={x.publicUrl} newTab>
              Open Its Address
            </MenuLink>
          )}
          {x.canGoBack && <MenuSeparator />}
          {x.canGoBack && (
            <MenuItem icon={<Undo2 />} onSelect={back.show}>
              Go Back…
            </MenuItem>
          )}
          <MenuItem icon={<Trash2 />} danger onSelect={remove.show}>
            Remove…
          </MenuItem>
        </MenuContent>
      </MenuRoot>
      <SettingsDialog key={`settings-${settings.key}`} extension={x} open={settings.open} onClose={settings.close} />
      <UpdateDialog key={`update-${update.key}`} extension={x} open={update.open} onClose={update.close} />
      <GoBackDialog extension={x} open={back.open} onClose={back.close} />
      <RemoveDialog extension={x} open={remove.open} onClose={remove.close} />
    </div>
  )
}

/** It was asked to take back what it made; what it has not yet is here. */
function Leaving({ extension: x }: { extension: Extension }) {
  const anyway = useDialog()
  const now = useNow(30_000)
  const left = x.left ?? []
  useEscapeTo(LIST)
  return (
    <>
      <BackHeader title={x.name} to={LIST} />
      <div className="mb-8 flex items-start justify-between gap-6 max-sm:flex-col max-sm:gap-5">
        <StateLine as="h2" tone={toneOf(x.tone)} busy={x.busy} aside={leavingWords(x, now)}>
          {x.label}
        </StateLine>
        <Button variant="destructive" className="max-sm:ml-6.5" onClick={() => anyway.show()}>
          Remove Anyway…
        </Button>
      </div>
      <Group title="Still There">
        {left.length === 0 ? <EmptyRow>Nothing it has told of</EmptyRow> : left.map((l) => <Row key={l} title={l} whole />)}
      </Group>
      <RemoveAnywayDialog extension={x} open={anyway.open} onClose={anyway.close} />
    </>
  )
}

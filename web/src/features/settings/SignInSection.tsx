import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Pencil, Plus, RefreshCw, Trash2, UserPlus, UserX, Users } from 'lucide-react'
import { ActionRow, EmptyRow, Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Segmented } from '@/components/ui/Tabs'
import { api, errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { pluralize } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, meQuery } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import type { SignInProvider } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useWorkspace } from '@/lib/workspace'
import { MenuFacts } from './MenuFacts'
import { roleLabel } from './people/people'
import { GroupsDialog } from './signin/GroupsDialog'
import { ProviderDialog } from './signin/ProviderDialog'
import { ProviderMark } from './signin/ProviderMark'
import { presetOf, whereOf } from './signin/providers'
import { ScimDialogs } from './signin/ScimDialogs'
import { useScim } from './signin/useScim'
import { Whole } from './Whole'

type Settings = Awaited<ReturnType<typeof api.signInSettings>>

/**
 * Settings → People → Sign-In (ADR 0065, ADR 0073): the accounts people can sign in with besides a
 * password (OpenID Connect, SAML, GitHub), and who still has a password.
 */
export function SignInSection() {
  const qc = useQueryClient()
  const { workspaces } = useWorkspace()
  // A provider sends people back to a public address, which a private installation (ADR 0099) has not.
  const isPrivate = useQuery(meQuery).data?.door === 'none'
  const settings = useQuery({ queryKey: keys.signInSettings, queryFn: api.signInSettings })
  const failure = useFailure(settings)
  /** A provider that exists, or a new one. */
  const editing = useDialog<SignInProvider | undefined>()
  const grouping = useDialog<SignInProvider>()
  const removing = useDialog<SignInProvider>()
  const [fresh, markFresh] = useFresh(2400)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.signInSettings })
    void qc.invalidateQueries({ queryKey: keys.signInOptions })
  }
  const scim = useScim(refresh)
  const policy = useMutation({ mutationFn: api.putSignInPolicy, onSettled: refresh })
  const remove = useMutation({
    mutationFn: (p: SignInProvider) => api.deleteSignInProvider(p.id),
    onSuccess: (_r, p) => {
      removing.close()
      withViewTransition(() => qc.setQueryData<Settings>(keys.signInSettings, (d) => d && { ...d, providers: d.providers.filter((x) => x.id !== p.id) }))
      refresh()
    },
  })

  const s = settings.data
  const lastTime = useRowsLastTime('sign-in', s && s.providers.length + 1, 2)
  if (failure) return <PageError message={errorMessage(failure)} onRetry={settings.refetch} />
  if (!s) return <SkeletonRows rows={lastTime} mark />
  const onlyProviders = policy.isPending ? policy.variables : s.policy.providersOnly
  const add = () => editing.show(undefined)
  return (
    <Groups>
      <Group>
        {s.providers.map((p) => (
          <div key={p.id} style={{ viewTransitionName: `provider-${p.id}` }} className={cn(fresh === p.id && 'animate-row-fresh')}>
            <Row
              lead={<ProviderMark preset={presetOf(p)} className="size-5" />}
              title={<Whole>{p.name}</Whole>}
              value={domains(p)}
              onPress={() => editing.show(p)}
              menuLabel={`More for ${p.name}`}
              menu={
                <>
                  <MenuFacts>
                    {[
                      whereOf(p),
                      p.joinWorkspaceId && `New people join ${workspaces.find((w) => w.id === p.joinWorkspaceId)?.name ?? 'a workspace'} as ${roleLabel(p.joinRole).toLowerCase()}s`,
                      p.groupMappings.length > 0 && `${pluralize(p.groupMappings.length, 'group gives', 'groups give')} workspaces${p.requireGroup ? ', nobody else signs in' : ''}`,
                      p.scim && 'Adds people through SCIM',
                    ]}
                  </MenuFacts>
                  <MenuItem icon={<Pencil />} onSelect={() => editing.show(p)}>
                    Edit…
                  </MenuItem>
                  {p.kind !== 'github' && (
                    <>
                      <MenuItem icon={<Users />} onSelect={() => grouping.show(p)}>
                        Groups…
                      </MenuItem>
                      {p.scim ? (
                        <>
                          <MenuItem icon={<RefreshCw />} onSelect={() => scim.asking.show({ provider: p, ask: 'token' })}>
                            New SCIM Token…
                          </MenuItem>
                          <MenuItem icon={<UserX />} onSelect={() => scim.asking.show({ provider: p, ask: 'off' })}>
                            Turn Off SCIM…
                          </MenuItem>
                        </>
                      ) : (
                        <MenuItem icon={<UserPlus />} onSelect={() => scim.change.mutate({ provider: p, on: true })}>
                          Turn On SCIM
                        </MenuItem>
                      )}
                    </>
                  )}
                  {p.kind === 'saml' ? (
                    <>
                      <MenuItem icon={<Copy />} onSelect={() => void copyText(s.samlEntityId, 'Entity ID')}>
                        Copy Entity ID
                      </MenuItem>
                      <MenuItem icon={<Copy />} onSelect={() => void copyText(s.samlAcsUrl, 'ACS URL')}>
                        Copy ACS URL
                      </MenuItem>
                    </>
                  ) : (
                    <MenuItem icon={<Copy />} onSelect={() => void copyText(s.redirectUri, 'Redirect URI')}>
                      Copy Redirect URI
                    </MenuItem>
                  )}
                  <MenuSeparator />
                  <MenuItem danger icon={<Trash2 />} onSelect={() => removing.show(p)}>
                    Remove…
                  </MenuItem>
                </>
              }
            />
          </div>
        ))}
        {isPrivate ? (
          <EmptyRow>People can sign in with other accounts once this installation is published</EmptyRow>
        ) : s.providers.length > 0 ? (
          <ActionRow icon={<Plus />} onPress={add}>
            Add Provider
          </ActionRow>
        ) : (
          <EmptyRow
            action={
              <Button variant="primary" size="sm" onClick={add}>
                Add Provider
              </Button>
            }
          >
            Everyone signs in with a password
          </EmptyRow>
        )}
      </Group>
      {s.providers.length > 0 && (
        <Group>
          <Row title="Passwords">
            <Segmented
              label="Who can sign in with a password"
              value={onlyProviders ? 'admins' : 'all'}
              onChange={(v) => policy.mutate(v === 'admins')}
              options={[
                { value: 'all', label: 'Everyone' },
                { value: 'admins', label: 'Administrators' },
              ]}
            />
          </Row>
        </Group>
      )}

      <ProviderDialog
        key={`provider-${editing.key}`}
        open={editing.open}
        provider={editing.item}
        addresses={s}
        hasGitHub={s.providers.some((p) => p.kind === 'github')}
        onClose={editing.close}
        onSaved={(p) => {
          refresh()
          if (!editing.item) markFresh(p.id)
        }}
      />
      <GroupsDialog key={`groups-${grouping.key}`} open={grouping.open} provider={grouping.item} onSaved={refresh} onClose={grouping.close} />
      <ScimDialogs {...scim} />
      <ConfirmDialog
        open={removing.open}
        onOpenChange={(o) => !o && removing.close()}
        title={`Remove ${removing.item?.name}?`}
        description={
          s.providers.length === 1 && s.policy.providersOnly
            ? 'Everyone signs in with a password again. Their accounts stay.'
            : 'Whoever signs in with it needs another way in from now on. Their accounts stay.'
        }
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
        onConfirm={() => removing.item && remove.mutate(removing.item)}
      />
    </Groups>
  )
}

/** Whom it is for, when it is not for everyone: "@example.com and 2 more". */
function domains(p: SignInProvider) {
  const [first, ...rest] = p.allowedDomains
  if (!first) return undefined
  return (
    <span title={p.allowedDomains.map((d) => `@${d}`).join('\n')} className="block max-w-40 truncate sm:max-w-80">
      {`@${first}${rest.length ? ` and ${rest.length} more` : ''}`}
    </span>
  )
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Navigate, useNavigate } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { installExtensionRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { EmptyRow, Group, Groups, Row, ShowMore } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { PageError } from '@/components/ui/EmptyState'
import { Form, Wanted } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { InstallationSettings } from '@/features/settings/InstallationSettings'
import { useEscapeTo } from '@/features/settings/panes'
import { api } from '@/lib/api'
import type { ExtensionPreview } from '@/lib/extensions'
import { still } from '@/lib/motion'
import { keys, useIsAdmin } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { BuildServerFields } from './BuildServers'
import { ItCan } from './ItCan'
import { previewQuery } from './preview'
import { useProjectChoices, type Choice } from './projects'
import { SettingGroupRows, SettingRows } from './SettingFields'
import { changedPreview, changesOf, draftOf, serversOf, wrongSettings, type SettingDraft } from './settings'
import { Standing } from './Standing'
import { pageLink } from './view/ways'

const FIRST = 10
const LIST = { to: '/settings/$pane', params: { pane: 'extensions' } } as const

/** What an extension asks for before it is installed (ADR 0129): what stands here is what is agreed to, and what will run. */
export function InstallPage() {
  const { source } = installExtensionRoute.useSearch()
  const isAdmin = useIsAdmin()
  useEscapeTo(LIST)
  if (!source) return <Navigate {...LIST} replace />
  return (
    <InstallationSettings pane="extensions" page="extensions/install">
      {isAdmin ? <Install key={source} source={source} /> : <NotYours who="administrators" />}
    </InstallationSettings>
  )
}

function Install({ source }: { source: string }) {
  const q = useQuery(previewQuery({ source }))
  const failure = useFailure(q)
  if (!q.data || failure) {
    const heading = <h1 className="sr-only">Install an Extension</h1>
    if (failure)
      return (
        <>
          {heading}
          <PageError title="This extension cannot be installed" error={failure} onRetry={() => q.refetch()} />
        </>
      )
    return (
      <div className="flex animate-appear flex-col gap-8" role="status" aria-label="Loading">
        {heading}
        <Skeleton className="mt-2 h-6 w-48" />
        <SkeletonRows rows={3} mark />
      </div>
    )
  }
  return <Agree source={source} preview={q.data} />
}

function Agree({ source, preview: p }: { source: string; preview: ExtensionPreview }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const projects = useProjectChoices()
  const [chosen, setChosen] = useState<string[]>([])
  const [draft, setDraft] = useState<SettingDraft>({})
  const [groups, setGroups] = useState<string[]>([])
  const [servers, setServers] = useState(() => draftOf(p.buildServers))
  const [changed, setChanged] = useState(false)
  const top = useRef<HTMLDivElement>(null)
  const { queryKey } = previewQuery({ source })
  const install = useMutation({
    mutationFn: () => api.installExtension({ source, consent: p.consent, projects: p.projects ? chosen : [], settings: changesOf(p.settings, draft, groups), buildServers: p.buildServers && serversOf(servers) }),
    meta: { silent: true }, // shown on the page
    onSuccess: async (x) => {
      qc.setQueryData(keys.extension(x.id), x)
      void qc.invalidateQueries({ queryKey: keys.extensions })
      await navigate({ ...pageLink(x.id, 'home'), replace: true })
      qc.removeQueries({ queryKey })
    },
    onError: async (e) => {
      const now = changedPreview(e)
      if (!now) return
      // Nothing was installed: what it asks for now is read, and agreed to, anew.
      if (now === true) await qc.refetchQueries({ queryKey })
      else qc.setQueryData(queryKey, now)
      setServers((s) => s ?? draftOf(qc.getQueryData<ExtensionPreview>(queryKey)?.buildServers))
      setChanged(true)
      top.current?.scrollIntoView({ block: 'end', behavior: still() ? 'auto' : 'smooth' })
    },
  })
  const wrong = wrongSettings(install.error)
  const fill = (name: string, value: string) => {
    setDraft((d) => ({ ...d, [name]: value }))
    if (install.error) install.reset()
  }
  const alone = p.settings.filter((s) => !s.group)
  const error = install.error && !wrong && !changedPreview(install.error) ? install.error : null
  const none = p.projects && chosen.length === 0 && projects.all.length > 0
  return (
    <Form onSend={() => install.mutate()}>
      <div ref={top} className="scroll-mt-10">
        <h1 className="text-heading leading-tight font-semibold tracking-[-0.025em] break-words">{p.name}</h1>
        <p className="mt-2 text-lead text-pretty break-words text-fg-muted">{p.about}</p>
        <Standing standing={p.standing} className="mt-3" />
        {changed && (
          <p role="alert" className="mt-3 text-body text-pretty text-warning">
            It changed while you were here, so nothing was installed. This is what it asks for now.
          </p>
        )}
      </div>
      <Groups className="mt-8">
        <ItCan preview={p} />
        {p.projects && (
          <Wanted wants={none && 'Choose a project'} className="px-1">
            <Projects {...projects} chosen={chosen} onChange={setChosen} />
          </Wanted>
        )}
        {p.buildServers && servers && (
          <Group title="Build Servers">
            <div className="px-5 py-4">
              <BuildServerFields draft={servers} onChange={setServers} />
            </div>
          </Group>
        )}
        {alone.length > 0 && (
          <Group title="Settings">
            <SettingRows settings={alone} draft={draft} errors={wrong} onChange={fill} />
          </Group>
        )}
        <SettingGroupRows settings={p.settings} draft={draft} errors={wrong} onChange={fill} groups={groups} onGroups={setGroups} />
      </Groups>
      <div className="mt-8 flex flex-col gap-4">
        <FormError error={error} />
        <div className="flex justify-end gap-2">
          <Button onClick={() => void navigate(LIST)}>Cancel</Button>
          <Button type="submit" variant="primary" loading={install.isPending}>
            Install
          </Button>
        </div>
      </div>
    </Form>
  )
}

/** Which projects it is given. None is chosen for anybody. */
function Projects({ all, loading, chosen, onChange }: { all: Choice[]; loading: boolean; chosen: string[]; onChange: (ids: string[]) => void }) {
  const [more, setMore] = useState(false)
  if (loading) return <SkeletonRows rows={2} />
  const shown = more || all.length <= FIRST + 1 ? all : all.slice(0, FIRST)
  return (
    <Group title="Projects">
      {all.length === 0 && <EmptyRow>No projects yet</EmptyRow>}
      {shown.map((p) => {
        const on = chosen.includes(p.id)
        return (
          <button
            key={p.id}
            type="button"
            role="checkbox"
            aria-checked={on}
            onClick={() => onChange(on ? chosen.filter((id) => id !== p.id) : [...chosen, p.id])}
            className="block w-full text-left transition-colors first:rounded-t-card last:rounded-b-card hover:bg-surface-2/70 focus-visible:-outline-offset-2"
          >
            <Row title={p.name} value={p.where} className="flex-nowrap!">
              <CheckboxMark checked={on} />
            </Row>
          </button>
        )
      })}
      <ShowMore left={all.length - shown.length} onPress={() => setMore(true)} />
    </Group>
  )
}

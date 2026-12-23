import { Group } from '@/components/Pane'
import { errorMessage } from '@/lib/api'
import { REQUEST_METHODS } from '@/lib/cron'
import { checkHeaders, checkRequestSize, checkRequestURL } from './checks'
import { withValue } from './config'
import { ChoiceRow, FieldRow, NumberRow, TextRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

/** A cron job that only sends an HTTP request (ADR 0118): which one, and how hard it tries. */
export function RequestSource() {
  const { request } = useSettings().config.source
  return (
    <Group>
      <TextRow
        path="source.request.url"
        hint="${{NAME}} is a variable of this service, here and in the headers and the body."
        example="https://api.example.com/jobs"
        check={(text) => (text ? checkRequestURL(text) : 'It needs a URL to call.')}
        mono
        long
      />
      <MethodRow />
      <HeadersRow />
      <TextRow path="source.request.body" hint="Sent as JSON when it is JSON." placeholder="None" check={(body) => checkRequestSize({ ...request, body })} mono lines />
      <NumberRow path="source.request.retries" hint="How often a request that failed is sent again: after 1 second, then 2, 4 and so on." placeholder="0" min={0} max={10} step={{ min: 0, max: 10 }} />
      <NumberRow path="source.request.timeoutSeconds" hint="How long each try may take." placeholder="30" unit="s" min={1} max={3600} />
    </Group>
  )
}

function MethodRow() {
  const { config } = useSettings()
  const save = useSave()
  return (
    <ChoiceRow
      id="source.request.method"
      title="Method"
      waiting={useWaiting(['source.request.method'])}
      problem={save.error ? errorMessage(save.error) : undefined}
      value={config.source.request?.method || 'GET'}
      options={REQUEST_METHODS.map((m) => ({ value: m, label: m }))}
      onPick={(method) => save.mutate((c) => withValue(c, 'source.request.method', method))}
    />
  )
}

const lines = (text: string) => text.split('\n').map((l) => l.trim()).filter(Boolean)

function HeadersRow() {
  const { config } = useSettings()
  const save = useSave()
  return (
    <FieldRow
      id="source.request.headers"
      title="Headers"
      hint="One on each line. Keep a token in a variable."
      waiting={useWaiting(['source.request.headers'])}
      value={(config.source.request?.headers ?? []).join('\n')}
      onSave={(text) => save.mutateAsync((c) => withValue(c, 'source.request.headers', lines(text)))}
      placeholder="None"
      example="Authorization: Bearer ${{TOKEN}}"
      check={(text) => checkHeaders(lines(text)) ?? checkRequestSize({ ...config.source.request, headers: lines(text) })}
      mono
      lang="headers"
      lines
    />
  )
}

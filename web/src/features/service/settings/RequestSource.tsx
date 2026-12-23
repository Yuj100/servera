import { Group } from '@/components/Pane'
import { errorMessage } from '@/lib/api'
import { REQUEST_METHODS } from '@/lib/cron'
import { checkHeaders, checkRequestURL } from './checks'
import { withValue } from './config'
import { ChoiceRow, FieldRow, NumberRow, TextRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

/** A cron job that only sends an HTTP request (ADR 0116): which one, and how hard it tries. */
export function RequestSource() {
  return (
    <Group>
      <TextRow
        path="source.request.url"
        hint="${{NAME}} stands for a variable of this service, here and in the headers and the body."
        placeholder="https://api.example.com/jobs"
        check={(text) => (text ? checkRequestURL(text) : 'It needs a URL to call.')}
        mono
        long
      />
      <MethodRow />
      <HeadersRow />
      <TextRow path="source.request.body" hint="Sent as JSON when it is JSON. Shift and Enter begin a new line." placeholder="None" mono long />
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
      hint="One on each line, as Name: value. Shift and Enter begin a new line. Keep a secret in a variable and write ${{NAME}}."
      waiting={useWaiting(['source.request.headers'])}
      value={(config.source.request?.headers ?? []).join('\n')}
      onSave={(text) => save.mutateAsync((c) => withValue(c, 'source.request.headers', lines(text)))}
      placeholder="None"
      check={(text) => checkHeaders(lines(text))}
      mono
      long
    />
  )
}

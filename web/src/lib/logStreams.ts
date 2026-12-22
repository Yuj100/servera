// The log of a deployment as it is written, and what every log line needs before it is shown.
import { useEffect, useState } from 'react'
import { streamUrls } from './api'
import { useSignIns } from './session'
import type { Deployment, DeploymentLogLine, UUID } from './types'

const MAX_LINES = 10_000

export type StreamState = 'connecting' | 'live' | 'ended' | 'reconnecting' | 'error'

// eslint-disable-next-line no-control-regex
const ANSI_RE = /\u001b\[[0-9;?]*[ -/]*[@-~]|\u001b\][^\u0007]*(\u0007|\u001b\\)|\u001b[@-Z\\-_]/g

/** Removes ANSI escape sequences and carriage returns so logs render as plain text. */
export function stripAnsi(s: string): string {
  return s.replace(ANSI_RE, '').replace(/\r/g, '')
}

function parse<T>(e: Event): T | null {
  if (!(e instanceof MessageEvent) || typeof e.data !== 'string') return null
  try {
    return JSON.parse(e.data) as T
  } catch {
    return null
  }
}

function cap<T>(lines: T[]): T[] {
  return lines.length > MAX_LINES ? lines.slice(lines.length - MAX_LINES) : lines
}

export interface DeploymentLogsResult {
  lines: DeploymentLogLine[]
  deployment: Deployment | null
  state: StreamState
}

interface Keyed<T> {
  key: string
  value: T
}

/** Streams build + deploy logs of one deployment until it reaches a final state. */
export function useDeploymentLogs(deploymentId: UUID | null): DeploymentLogsResult {
  const initial: DeploymentLogsResult = { lines: [], deployment: null, state: 'connecting' }
  const [data, setData] = useState<Keyed<DeploymentLogsResult>>({ key: '', value: initial })
  const key = `${deploymentId ?? ''} ${useSignIns()}`

  useEffect(() => {
    if (!deploymentId) return
    // Updates for an older stream are ignored; the first update for this one starts fresh.
    const update = (fn: (v: DeploymentLogsResult) => DeploymentLogsResult) =>
      setData((prev) => ({ key, value: fn(prev.key === key ? prev.value : initial) }))
    let lastSeq = 0
    let ended = false
    const es = new EventSource(streamUrls.deploymentLogs(deploymentId), { withCredentials: true })
    es.onopen = () => update((v) => ({ ...v, state: 'live' }))
    es.addEventListener('logs', (e) => {
      const batch = parse<DeploymentLogLine[]>(e)
      if (!batch?.length) return
      // The stream restarts from the beginning after a reconnect; skip what we already have.
      const fresh = batch.filter((l) => l.seq > lastSeq).map((l) => ({ ...l, line: stripAnsi(l.line) }))
      if (!fresh.length) return
      lastSeq = fresh[fresh.length - 1].seq
      update((v) => ({ ...v, lines: cap(v.lines.concat(fresh)) }))
    })
    es.addEventListener('deployment', (e) => {
      const d = parse<Deployment>(e)
      if (d) update((v) => ({ ...v, deployment: d }))
    })
    es.addEventListener('end', () => {
      ended = true
      es.close()
      update((v) => ({ ...v, state: 'ended' }))
    })
    es.onerror = () => {
      if (ended) return
      const state: StreamState = es.readyState === EventSource.CLOSED ? 'error' : 'reconnecting'
      update((v) => ({ ...v, state }))
    }
    return () => es.close()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  return data.key === key ? data.value : initial
}

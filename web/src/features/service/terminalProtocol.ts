// The exec WebSocket's protocol (internal/server/exec.go), shared by the terminal and its tests.

export type TerminalMode = 'shell' | 'db'

/** The exec WebSocket's messages (internal/server/exec.go). */
export interface ExecMessage {
  type: 'stdout' | 'stderr' | 'exit' | 'error'
  data?: string
  code?: number
  message?: string
}

const encoder = new TextEncoder()

export function toBase64(text: string): string {
  let bin = ''
  for (const b of encoder.encode(text)) bin += String.fromCharCode(b)
  return btoa(bin)
}

export function fromBase64(data: string): Uint8Array {
  const bin = atob(data)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export function execURL(
  serviceId: string,
  environmentId: string,
  mode: TerminalMode,
  replica: number,
  cols: number,
  rows: number,
  loc: Pick<Location, 'protocol' | 'host'> = location,
): string {
  const params = new URLSearchParams({
    environment: environmentId,
    mode,
    tty: '1',
    replica: String(replica),
    cols: String(cols),
    rows: String(rows),
  })
  const scheme = loc.protocol === 'https:' ? 'wss' : 'ws'
  return `${scheme}://${loc.host}/api/v1/services/${serviceId}/exec?${params}`
}

/** How a session came to its end. */
export type End =
  | { by: 'exit'; code: number }
  /** The image has no shell to open. */
  | { by: 'no shell' }
  /** The connection broke; the shell went with it. */
  | { by: 'loss' }
  | { by: 'error'; message: string }

/** Why nothing runs in the terminal any more, in one line. */
export function endLine(end: End, name: string, now: { running: boolean; replaced: boolean }): string {
  if (end.by === 'no shell') return 'This image has no shell'
  if (!now.running) return `${name} is not running any more`
  if (end.by === 'error') return sentence(end.message)
  if (now.replaced) return 'A newer deployment took its place'
  if (end.by === 'loss') return 'The connection was lost'
  return end.code === 0 ? 'The session ended' : `The session ended with exit code ${end.code}`
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/**
 * Why the server refused a session. A browser cannot read what a WebSocket was answered, but the same
 * request without the upgrade is answered the same.
 */
export async function whyRefused(url: string): Promise<string> {
  try {
    const res = await fetch(url.replace(/^ws/, 'http'))
    if (res.status === 426) return 'A proxy in front of Servera does not let WebSockets through'
    const { error } = (await res.json()) as { error?: string }
    if (error) return error
  } catch {
    // no answer, or not Servera's
  }
  return 'Servera did not answer'
}

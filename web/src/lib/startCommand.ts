import type { ServiceConfig } from './types'

/** What a shell takes as one word as it stands (ShellJoin in internal/compose/compose.go). */
const PLAIN = /^[^\s'"\\$`!*?[\]{}()<>|&;#~]+$/

const word = (text: string) => (PLAIN.test(text) ? text : `'${text.replaceAll("'", "'\\''")}'`)

/**
 * Arguments that run without a shell (ADR 0132) in one line, as a shell would be given them: an edited line is
 * an ordinary start command, with a shell around it. A ${{NAME}} is therefore the variable that a shell reads.
 */
export const written = (args: readonly unknown[]): string =>
  args
    .map((arg) => {
      const parts = String(arg).split(/\$\{\{\s*([A-Za-z_]\w*)\s*\}\}/)
      return parts.length === 1 ? word(parts[0]) : parts.map((part, i) => (i % 2 ? `"$${part}"` : part && word(part))).join('')
    })
    .join(' ')

/** What a service starts with, in one line; empty when that is its image's own. */
export const startText = ({ startCommand, startArgs }: ServiceConfig['deploy']): string => startCommand || written(startArgs ?? [])

/**
 * What a typed line saves: a start command, or the arguments that run now, once it is their line again. The
 * list is always there, for the server keeps what it is not told.
 */
export const typedStart = (text: string, running?: ServiceConfig['deploy']) =>
  running && text === startText(running)
    ? { startCommand: running.startCommand, startArgs: running.startArgs ?? [] }
    : { startCommand: text || undefined, startArgs: [] }

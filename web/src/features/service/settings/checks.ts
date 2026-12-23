// What a setting's field takes (Validate in internal/model/config.go), and why not, in a sentence.
import { readImage } from '@/features/add/understand'
import { count } from '@/lib/format'
import type { SourceConfig } from '@/lib/types'

/** Undefined when the text can be saved; otherwise what is wrong with it. Empty leaves a setting unset. */
export type Check = (text: string) => string | undefined

const matches =
  (pattern: RegExp, why: string): Check =>
  (text) =>
    text === '' || pattern.test(text) ? undefined : why

export const wholeNumber =
  (min: number, max: number): Check =>
  (text) =>
    text === '' || (/^\d+$/.test(text) && Number(text) >= min && Number(text) <= max) ? undefined : `Use a whole number from ${count(min)} to ${count(max)}.`

/** Any amount, a fraction too, up to a most that makes sense. */
export const checkAmount =
  (max = Infinity): Check =>
  (text) =>
    text === '' || (/^\d+(\.\d+)?$/.test(text) && Number(text) <= max) ? undefined : max < Infinity ? `Use a number up to ${count(max)}.` : 'Use a number.'

/** As Add reads it: its page or the command that pulls it names an image too. */
export const checkImage: Check = (text) => (text === '' || readImage(text) ? undefined : 'An image has a name like ghcr.io/owner/app:1.2, in lower case.')
export const checkUser = matches(/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,31}(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,31})?$/, 'Use a name or a number, with an optional group: 1000:1000.')
export const checkAbsolute = matches(/^\/.{0,254}$/, 'Start with a slash: /app.')
export const checkHTTPPath = matches(/^\//, 'Start with a slash: /health.')
/** Where a request goes; with a variable in it, only the server knows. */
export const checkRequestURL: Check = (text) => {
  if (text.includes('${{')) return /\s/.test(text.replace(/\$\{\{[^{}]*\}\}/g, '')) ? 'A URL has no spaces.' : undefined
  return /^https?:\/\/[^\s/]/i.test(text) && !/\s/.test(text) && URL.canParse(text) ? undefined : 'Use a whole address: https://api.example.com/jobs.'
}
/** Headers, a line each. */
export const checkHeaders = (lines: string[]): string | undefined => {
  const wrong = lines.find((l) => !/^[\w!#$%&'*+.^`|~-]+:\s*\S/.test(l))
  return wrong && `Write “${wrong.length > 24 ? `${wrong.slice(0, 24)}…` : wrong}” as Name: value.`
}
/** All of it goes to the job as one argument, and no more fits into one. */
export const checkRequestSize = ({ url = '', headers = [], body = '' }: Partial<NonNullable<SourceConfig['request']>>): string | undefined =>
  new TextEncoder().encode([url, ...headers, body].join('')).length > 64 * 1024 ? 'The URL, the headers and the body can have 64 KB together.' : undefined
/** A folder or file of the repository. */
export const checkInside: Check = (text) => (text.includes('..') ? 'It has to be inside the repository.' : undefined)
export const checkStaticDir: Check = (text) => {
  if (text.startsWith('/') || text.split('/').includes('..')) return 'It has to be inside the root directory, without a slash in front.'
  return /^[\p{L}\p{N}._@+~/-]*$/u.test(text) ? undefined : 'Use only letters, digits and . _ - @ + ~ /'
}
/** Where a volume is mounted: a folder of its own. */
export const checkMountPath: Check = (text) => {
  if (!text.startsWith('/')) return 'Start with a slash: /data.'
  return /^\/+$/.test(text) || text.split('/').includes('..') ? 'Use a folder of its own, like /data.' : undefined
}

/** A domain and a port as they were meant, when an address was pasted: "https://shop.acme.dev:8080/cart". */
export function readAddress(text: string): { hostname: string; port?: string } {
  const [, name, port] = /^([^/:?#]*)(?::(\d+)(?=[/?#]|$))?/.exec(text.trim().replace(/^[a-z]+:\/\//i, '')) ?? []
  const typed = (name ?? '').toLowerCase().replace(/\.$/, '')
  // "müller.de" is stored as DNS has it: "xn--mller-kva.de".
  let hostname = typed
  if (/[^ -~]/.test(typed)) {
    try {
      hostname = new URL(`http://${typed}`).hostname
    } catch {
      // It stays as typed, and is told to be no domain.
    }
  }
  return { hostname, port }
}

export const checkDomain: Check = (text) =>
  text === '' || /^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$/.test(text) ? undefined : 'A domain looks like app.example.com.'

// ---- sizes ----------------------------------------------------------------------------------------

const GB = 1024

/** "512 MB", "1.5 GB", "2g": what someone means by a size, in MB. A small bare number is gigabytes. */
export function parseMemory(text: string): number | undefined {
  const m = /^(\d+(?:[.,]\d+)?)\s*(m|mb|mib|g|gb|gib)?$/i.exec(text.trim())
  if (!m) return undefined
  const n = Number(m[1].replace(',', '.'))
  const inGB = m[2] ? /^g/i.test(m[2]) : n < 64
  return Math.round(inGB ? n * GB : n)
}

/** A limit as it is set, to the megabyte: 1536 is "1.5 GB", 1300 stays "1300 MB". */
export const memoryText = (mb: number): string => (mb >= GB && Number.isInteger((mb / GB) * 4) ? `${mb / GB} GB` : `${mb} MB`)

export const checkMemory: Check = (text) => {
  const mb = parseMemory(text)
  if (text === '') return undefined
  if (mb === undefined) return 'Use a size like 512 MB or 2 GB.'
  return mb < 16 ? 'Nothing runs in less than 16 MB.' : undefined
}

/** "0.5", "2 vCPU", "500m": a share of the server's processors. */
export function parseCPU(text: string): number | undefined {
  const m = /^(\d+(?:[.,]\d+)?|[.,]\d+)\s*(m|v?cpus?|cores?)?$/i.exec(text.trim())
  if (!m) return undefined
  const n = Number(m[1].replace(',', '.'))
  return Math.round((m[2] === 'm' ? n / 1000 : n) * 100) / 100
}

export const cpuText = (cpus: number): string => `${cpus} vCPU`

export const checkCPU: Check = (text) => {
  const cpus = parseCPU(text)
  if (text === '') return undefined
  if (cpus === undefined) return 'Use a number of processors, like 0.5 or 2.'
  return cpus < 0.05 ? 'Use at least 0.05.' : undefined
}

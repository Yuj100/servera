import { imageName } from './names'

/** Options that stand alone; any other is followed by its value. */
const ALONE = new Set(['detach', 'init', 'interactive', 'no-healthcheck', 'oom-kill-disable', 'privileged', 'publish-all', 'quiet', 'read-only', 'rm', 'sig-proxy', 'tty'])
const SHORT: Record<string, string> = { d: 'detach', e: 'env', h: 'hostname', i: 'interactive', l: 'label', m: 'memory', p: 'publish', P: 'publish-all', q: 'quiet', t: 'tty', u: 'user', v: 'volume', w: 'workdir' }

/** Stands for what the shell would have worked out: "$(openssl rand -hex 32)". */
const WORKED_OUT = '\uE000'
const known = (value: string) => !value.includes(WORKED_OUT)

/** The command in one line, wherever in a text it stands: a line that ends in "\\" goes on in the next. */
export const runLine = (text: string) => /^\s*(?:\$\s+|sudo\s+)*((?:docker|podman)\s+(?:container\s+)?run\s.+)$/m.exec(text.replace(/\s*\\\s*\n\s*/g, ' '))?.[1]

/**
 * A `docker run` command, as a README gives it, written as the Compose file that starts the same: the
 * import then carries its ports, volumes and variables, and names what it cannot.
 */
export function readRun(text: string): { image: string; content: string } | undefined {
  const command = runLine(text)?.replace(/^.*?\srun\s+/, '')
  if (!command) return undefined
  const words = split(command.replace(/\$\(\s*pwd\s*\)|\$\{?PWD\}?/gi, '.').replace(/\$\([^()]*\)|`[^`]*`/g, WORKED_OUT))

  const options: Array<[name: string, value: string]> = []
  let i = 0
  for (; words[i]?.startsWith('-'); i++) {
    const long = /^--([\w-]+)(?:=([\s\S]*))?$/.exec(words[i])
    if (long) options.push([long[1], long[2] ?? (ALONE.has(long[1]) ? 'true' : (words[++i] ?? ''))])
    // "-it", "-p80:80", "-dp 80:80"
    else {
      const letters = words[i].slice(1)
      const at = [...letters].findIndex((l) => !ALONE.has(SHORT[l] ?? l))
      if (at >= 0) options.push([SHORT[letters[at]] ?? letters[at], letters.slice(at + 1).replace(/^=/, '') || (words[++i] ?? '')])
    }
  }
  const [image, ...args] = words.slice(i)
  if (!image) return undefined

  const given = (name: string) => options.filter(([n]) => n === name).map(([, value]) => value)
  const every = (name: string) => given(name).filter(known)
  const one = (name: string) => every(name).at(-1)
  const mounts = [...given('volume').map(bind), ...given('mount').map(mounted)].filter((m) => m !== undefined)
  const named = mounts.filter((m) => /^\w[^:]*:/.test(m)).map((m) => m.slice(0, m.indexOf(':')))
  const network = one('network') ?? one('net')
  const name = (one('name') ?? imageName(image)).toLowerCase().replace(/^[^a-z0-9]+/, '').replace(/[^a-z0-9_-]+/g, '-')

  const service = {
    image,
    // Lists, as Docker runs both without a shell.
    entrypoint: every('entrypoint').slice(-1),
    command: args.filter(known),
    ports: every('publish'),
    expose: every('expose'),
    volumes: mounts,
    environment: Object.fromEntries(options.filter(([n]) => n === 'env').map(([, value]) => variable(value))),
    env_file: every('env-file'),
    user: one('user'),
    working_dir: one('workdir'),
    restart: one('restart'),
    cpus: one('cpus'),
    mem_limit: one('memory'),
    shm_size: one('shm-size'),
    healthcheck: { test: every('health-cmd').slice(-1).flatMap((c) => ['CMD-SHELL', c]) },
    // Not carried over, and said so in the import.
    network_mode: network === 'host' ? network : undefined,
    privileged: one('privileged') === 'true' || undefined,
    cap_add: every('cap-add'),
    devices: every('device'),
    gpus: one('gpus') && 'all',
  }
  return { image, content: yaml({ services: { [name]: service }, volumes: Object.fromEntries(named.map((v) => [v, null])) }) }
}

/**
 * The words of a command, as a shell tells them apart, up to where the next one begins. A "$" that it
 * would leave alone is doubled, as Compose writes one.
 */
function split(command: string): string[] {
  const words: string[] = []
  let word: string | undefined
  let quote = ''
  for (let i = 0; i < command.length; i++) {
    const c = command[i]
    if (c === '\\' && quote !== "'" && (!quote || '"\\$'.includes(command[i + 1]))) {
      const escaped = command[++i] ?? ''
      word = (word ?? '') + (escaped === '$' ? '$$' : escaped)
    } else if (c === quote) quote = ''
    else if (quote) word += quote === "'" && c === '$' ? '$$' : c
    else if (c === '"' || c === "'") {
      quote = c
      word ??= ''
    } else if (/\s/.test(c)) {
      if (word !== undefined) words.push(word)
      word = undefined
    } else if (/[;&|<>]/.test(c) || (c === '#' && word === undefined)) break
    else word = (word ?? '') + c
  }
  return word === undefined ? words : [...words, word]
}

/** "KEY=value"; a key alone, or a value the shell would have worked out, is asked for. */
function variable(text: string): [key: string, value: string] {
  const at = text.indexOf('=')
  const key = at < 0 ? text : text.slice(0, at)
  const value = text.slice(at + 1)
  return [key, at < 0 || !known(value) ? `\${${key}}` : value]
}

/** A folder of the machine is one wherever it is; its path may be one that only that machine knows. */
const bind = (volume: string) => volume.replace(/^[^:]*[$\uE000][^:]*/, '.')

/** "type=volume,source=data,target=/data" as "data:/data". */
function mounted(mount: string): string | undefined {
  const parts = Object.fromEntries(mount.split(',').map((p) => p.split('=')))
  const target = parts.target ?? parts.destination ?? parts.dst
  const source = parts.source ?? parts.src
  if (!target || parts.type === 'tmpfs') return undefined
  return source ? bind(`${source}:${target}`) : target
}

/** YAML with every text in quotes, as JSON writes them; what is not there is left out. */
function yaml(value: object, indent = ''): string {
  return Object.entries(value)
    .map(([key, v]: [string, unknown]) => {
      const name = `${indent}${key}:`
      if (v === undefined) return ''
      if (v === null) return `${name}\n`
      if (typeof v !== 'object') return `${name} ${JSON.stringify(v)}\n`
      const inside = Array.isArray(v) ? v.map((x) => `${indent}  - ${JSON.stringify(x)}\n`).join('') : yaml(v, `${indent}  `)
      return inside && `${name}\n${inside}`
    })
    .join('')
}

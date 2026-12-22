// Variables as .env text: what a file or a paste holds, and a list written as one.

export interface ParsedEnv {
  values: Record<string, string>
  /** The lines that could not be read, and why. */
  errors: Array<{ line: number; why: string }>
}

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/

export function isValidKey(key: string): boolean {
  return KEY_RE.test(key) && key.length <= 256
}

const escapes: Record<string, string> = { n: '\n', r: '\r', '"': '"', '\\': '\\' }

/** Where a quoted value ends: the index of its closing quote. Only a double-quoted one has escapes. */
function closing(text: string, q: string): number {
  for (let i = 0; i < text.length; i++) {
    if (q === '"' && text[i] === '\\') i++
    else if (text[i] === q) return i
  }
  return -1
}

/**
 * Reads KEY=value lines: comments, `export`, and values in single, double or back quotes, which may
 * run over several lines.
 */
export function parseDotenv(text: string): ParsedEnv {
  const values: Record<string, string> = {}
  const errors: ParsedEnv['errors'] = []
  const lines = text.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n').split('\n')
  for (let i = 0; i < lines.length; i++) {
    const refuse = (why: string) => void errors.push({ line: i + 1, why })
    const line = lines[i].trim().replace(/^export\s+/, '')
    if (!line || line.startsWith('#')) continue
    const eq = line.indexOf('=')
    if (eq <= 0) {
      refuse('expected NAME=value')
      continue
    }
    const key = line.slice(0, eq).trim()
    if (!isValidKey(key)) {
      refuse(`“${key}” cannot be a variable's name`)
      continue
    }
    const value = line.slice(eq + 1)
    const q = value.trim()[0]
    if (q !== '"' && q !== "'" && q !== '`') {
      // Only a "#" after a space starts a comment, so COLOR=#fff is a colour.
      const comment = value.search(/\s#/)
      values[key] = (comment >= 0 ? value.slice(0, comment) : value).trim()
      continue
    }
    // The rest of the text as it stands, so that a value over several lines keeps its own spaces.
    const first = lines[i].slice(lines[i].indexOf(q, lines[i].indexOf('=')) + 1)
    const rest = [first, ...lines.slice(i + 1)].join('\n')
    const end = closing(rest, q)
    if (end < 0) {
      refuse(`the quote after ${key}= is never closed`)
      continue
    }
    const body = rest.slice(0, end)
    i += body.split('\n').length - 1
    const after = rest.slice(end + 1).split('\n')[0].trim()
    if (after && !after.startsWith('#')) {
      refuse(`text after the closing quote of ${key}`)
      continue
    }
    values[key] = q === '"' ? body.replace(/\\([\s\S])/g, (whole, c: string) => escapes[c] ?? whole) : body
  }
  return { values, errors }
}

/** One value as it stands after NAME=, quoted only where parseDotenv would not read it back as it is. */
function dotenvValue(v: string): string {
  if (!/[\s#"'`\\]/.test(v)) return v
  // JSON and Windows paths stay readable in single quotes.
  if (/["\\]/.test(v) && !/['\n\r]/.test(v)) return `'${v}'`
  return `"${v.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\n/g, '\\n').replace(/\r/g, '\\r')}"`
}

/** Writes variables as NAME=value lines, by name, so that parseDotenv reads the same back. */
export function toDotenv(vars: Record<string, string>): string {
  return Object.keys(vars)
    .sort()
    .map((k) => `${k}=${dotenvValue(vars[k])}`)
    .join('\n')
}

/**
 * The variables in a text that was pasted where nobody asked for one: null unless it is .env text, so
 * that a key, a snippet of code or a sentence is never taken for it.
 */
export function pastedEnv(text: string): ParsedEnv | null {
  // A key in base64 ends in equal signs of its own: read as NAME= it would stand there as a name.
  if (!text.includes('=') || /^\s*[\w+/-]+={1,2}\s*$/.test(text)) return null
  const env = parseDotenv(text)
  const found = Object.keys(env.values).length
  return found > 0 && env.errors.length < found ? env : null
}

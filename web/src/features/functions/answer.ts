/** A body that is JSON, whatever its type says. */
export function looksJSON(s: string): boolean {
  const t = s.trim()
  return (t.startsWith('{') && t.endsWith('}')) || (t.startsWith('[') && t.endsWith(']'))
}

/** JSON indented, anything else as it is. */
export function pretty(body: string): string {
  if (!looksJSON(body)) return body
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}

/** A place in one of the function's files, as a line of its log names it. */
export interface Place {
  text: string
  path: string
  line: number
  column: number
}

// Where the agent puts a function's files (internal/agent/function.go), and how each runtime says a
// line: "index.ts:7:41", 'main.py", line 12', "index.php on line 3".
const PLACE = /\/fn\/app\/([\w./-]+?)(?::(\d+)(?::(\d+))?|", line (\d+)| on line (\d+))/g

/** A line of the log in its parts, so that a stack trace leads into the code. */
export function placesIn(text: string, files: string[]): Array<string | Place> {
  const out: Array<string | Place> = []
  let end = 0
  for (const m of text.matchAll(PLACE)) {
    if (!files.includes(m[1])) continue
    const from = m.index + '/fn/app/'.length
    out.push(text.slice(end, from), {
      text: text.slice(from, m.index + m[0].length),
      path: m[1],
      line: Number(m[2] ?? m[4] ?? m[5]),
      column: Number(m[3] ?? 1),
    })
    end = m.index + m[0].length
  }
  out.push(text.slice(end))
  return out.filter((p) => p !== '')
}

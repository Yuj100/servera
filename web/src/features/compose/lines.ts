/** Where a parser stopped: that line, and the one above it that says something. */
export interface Spot {
  line?: number
  at: string
  above: string
  aboveLine?: number
}

/** The settings of a path ("services.web.ports.[0]"), without its places in a list. */
export const steps = (path: string) => path.split('.').filter((p) => !p.startsWith('['))
/** A line that says nothing: empty, or a comment. */
const blank = (l: string) => /^\s*(#|$)/.test(l)
const indent = (l: string) => l.search(/\S|$/)

/** A Compose file by its lines, counted from one: where in it something stands. */
export class Lines {
  private lines: string[]
  constructor(content: string) {
    this.lines = content.split('\n')
  }

  /** The parser stops after the last line when something was left open: the last that says something is meant. */
  spot(msg: string): Spot {
    const said = Number(/\bline (\d+)\b/.exec(msg)?.[1] ?? 0)
    if (!said) return { at: '', above: '' }
    const line = this.upTo(said) || 1
    const above = this.upTo(line - 1)
    return { line, at: this.lines[line - 1], above: above ? this.lines[above - 1] : '', aboveLine: above || undefined }
  }

  private upTo(n: number): number {
    let line = Math.min(n, this.lines.length)
    while (line > 0 && blank(this.lines[line - 1])) line--
    return line
  }

  /** The setting without its colon: this line, or the one whose list or text runs down to it. */
  nameless(line = 0): number | undefined {
    for (let i = line; i > 0; i--) {
      const l = this.lines[i - 1]
      if (blank(l) || /^\s*- /.test(l)) continue
      if (!/:(\s|$)/.test(l)) return i
      if (i < line) break
    }
    return line || undefined
  }

  find(test: (l: string) => boolean): number | undefined {
    const i = this.lines.findIndex((l) => !blank(l) && test(l))
    return i < 0 ? undefined : i + 1
  }

  /** The one line that holds a word of the message. */
  only(word: string): number | undefined {
    const hits = word ? this.lines.flatMap((l, i) => (l.includes(word) ? [i + 1] : [])) : []
    return hits.length === 1 ? hits[0] : undefined
  }

  /** The line of a setting, by its path ("services.web.ports"), or of the last part of it that is there. */
  lineOf(path: string): number | undefined {
    let from = 0
    let parent = -1
    let line: number | undefined
    for (const key of steps(path)) {
      let at = -1
      const named = new RegExp(`^\\s*(?:- )?["']?${key.replace(/[^\w]/g, '\\$&')}["']?\\s*:(\\s|$)`)
      for (let i = from; i < this.lines.length; i++) {
        const l = this.lines[i]
        if (blank(l)) continue
        if (indent(l) <= parent) break // the block has ended
        if (named.test(l)) {
          at = i
          break
        }
      }
      if (at < 0) return line
      line = at + 1
      parent = indent(this.lines[at])
      from = at + 1
    }
    return line
  }
}

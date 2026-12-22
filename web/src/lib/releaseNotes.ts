import type { Release } from './types'

/** One thing a release brings: what it is in a few words, and the rest of what its notes say. */
export interface NewsItem {
  title: string
  /** Markdown; empty when the title says it all. */
  text: string
  /** The one kind that is said: it is a reason not to wait (ADR 0069). */
  security: boolean
}

export interface News {
  /** What has to be done or known first, as Markdown; "Nothing to do" is left out. */
  before: string[]
  /** What is new, what matters most first. */
  items: NewsItem[]
  /** Notes nobody wrote as a list: shown as they are. */
  text: string
}

const order = ['security', 'added', 'changed', 'removed', 'fixed']

/**
 * What an upgrade over these releases brings, newest first, as one list. The notes are
 * CHANGELOG.md's: sections of entries, most of them led by their gist in bold ("- **Functions.** A
 * service can be…").
 */
export function newsOf(releases: Release[]): News {
  const before: string[] = []
  const items: Array<NewsItem & { rank: number }> = []
  const loose: string[] = []
  for (const r of releases) {
    const { sections, intro } = sectionsOf(withLinks(r.notes, r.url))
    let entries = 0
    for (const [name, list] of sections) {
      entries += list.length
      if (name === 'upgrade notes') {
        before.push(...list.filter((t) => !/^nothing to do\b/i.test(t)))
        continue
      }
      const at = order.indexOf(name)
      for (const t of list) items.push({ ...itemOf(t), security: name === 'security', rank: at < 0 ? 1 : at })
    }
    if (entries === 0 && intro) loose.push(intro)
  }
  // A stable sort: within a kind the newest release stays first, and its own order is kept.
  items.sort((a, b) => a.rank - b.rank)
  return { before, items: items.map(({ title, text, security }) => ({ title, text, security })), text: loose.join('\n\n') }
}

/** The entries under each heading, each on one line, and what stands before the first of them. */
function sectionsOf(notes: string) {
  const sections = new Map<string, string[]>()
  const intro: string[] = []
  let section = ''
  let open: string[] | null = null // the list whose last entry the next line may go on
  for (const line of notes.replace(/\r\n/g, '\n').split('\n')) {
    const h = /^#{1,4}\s+(.+?)\s*$/.exec(line)
    const bullet = /^[-*]\s+(.*)$/.exec(line)
    if (h) {
      section = h[1].toLowerCase()
      open = null
    } else if (bullet) {
      open = sections.get(section) ?? []
      open.push(bullet[1].trim())
      sections.set(section, open)
    } else if (open && /^\s{2,}\S/.test(line)) {
      // A list inside an entry reads on as part of it.
      open[open.length - 1] += ` ${line.trim().replace(/^[-*]\s+/, '')}`
    } else if (!line.trim()) {
      if (!open) intro.push('')
    } else {
      open = null
      intro.push(line)
    }
  }
  return { sections, intro: intro.join('\n').trim() }
}

/** The bold gist, or the first sentence when the gist only begins one, or there is none. */
function itemOf(entry: string): NewsItem {
  const lead = /^\*\*(.+?)\*\*\s*/.exec(entry)
  if (lead && /[.:!?]["”')]*$/.test(lead[1])) return { title: titleOf(lead[1]), text: entry.slice(lead[0].length).trim(), security: false }
  const all = entry.replace(/\*\*/g, '')
  const end = /[.!?](?=\s+[A-Z(`"[])/.exec(all)
  const title = titleOf(end ? all.slice(0, end.index + 1) : all)
  if (title.length <= LONG) return { title, text: end ? all.slice(end.index + 1).trim() : '', security: false }
  // A sentence too long for a title gives its first part; the whole of it is then what opens.
  const at = [title.search(/[:;] /), title.lastIndexOf(', ', LONG), title.lastIndexOf(' (', LONG)].find((i) => i >= 12 && i <= LONG)
  if (at) return { title: title.slice(0, at), text: all, security: false }
  return title.length > LONG * 1.4 ? { title: `${title.slice(0, title.lastIndexOf(' ', LONG))}…`, text: all, security: false } : { title, text: '', security: false }
}

const LONG = 100

/** A title has no marks in it: no code, no links, no full stop. */
const titleOf = (md: string) =>
  md
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .trim()
    .replace(/[.:]$/, '')

/** Links to files of the repository, which the notes write as paths, open that release's copy. */
function withLinks(notes: string, page: string): string {
  const m = /^(https:\/\/[^/]+\/[^/]+\/[^/]+)\/releases\/tag\/([^/]+)$/.exec(page)
  return m ? notes.replace(/\]\((?!https?:|#)([^)\s]+)\)/g, (_, path) => `](${m[1]}/blob/${m[2]}/${path})`) : notes
}

// How well something fits what is typed. The order is the one people expect: the exact name, then names that
// start with it, then a word inside a name, then what else it is called, then its letters.

export interface Named {
  name: string
  /** What else people call it. */
  words?: string
  /** Where it is, as it stands beside the name: "storefront api" finds the api of Storefront. */
  where?: string
  /** What it is in beyond that, which is not shown. */
  within?: string
  /** The names of what it belongs to, the nearest first. The one typed in full is meant: "api logs" is not about api-gateway. */
  of?: string[]
  /** What it is or does, as good as its name: "volume" finds the volumes, "restart" what restarts. */
  is?: string
  /** A place or a setting of something: its own name has to be typed, not only that of what it belongs to. */
  part?: boolean
  /** It belongs to something that is neither open nor named, so whatever fits by itself comes first. */
  far?: boolean
  /** Nearness, 0 to 99: decides between what fits equally well, never against what fits better. */
  near?: number
}

const EXACT = 900
const STARTS = 800
const WORD = 750
/** A whole other word for it: "2fa" for two-step sign-in. What can be seen to fit comes before it. */
export const CALLED = 700
const RELATED = 600
const INSIDE = 500
const PLACE = 400
const NAMED = 100
const FAR = 200

/** Small letters without accents, words apart: "Storefront-API" and "storefront api" are one name. */
export function fold(text: string): string {
  return text
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[ıßøæœðþł]/g, (c) => FOLDED[c])
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()
}
const FOLDED: Record<string, string> = { ı: 'i', ß: 'ss', ø: 'o', æ: 'ae', œ: 'oe', ð: 'd', þ: 'th', ł: 'l' }

/** The words typed, folded; none when nothing that can be found was typed. */
export const typedWords = (query: string): string[] => fold(query).split(' ').filter(Boolean)

/** A word of `text` begins with `q`; `q` may be several words. Both are folded. */
export const hasWord = (text: string, q: string) => ` ${text}`.includes(` ${q}`)

// What was folded is kept: the same few hundred names are looked at with every letter typed.
const folded = new Map<string, string>()
function foldOnce(text: string | undefined): string {
  if (!text) return ''
  let f = folded.get(text)
  if (f === undefined) {
    if (folded.size > 20_000) folded.clear()
    folded.set(text, (f = fold(text)))
  }
  return f
}

/** One phrase against what a thing is called: 0 when it is not called that. */
function called(q: string, name: string, words: string, is: string | undefined): number {
  if (name === q || is === q) return EXACT
  if (name.startsWith(q)) return STARTS
  if (hasWord(name, q)) return WORD
  // "apitoken", "two step": spaces and dashes are no reason not to find it.
  if (q.length > 3 && name.replaceAll(' ', '').startsWith(q.replaceAll(' ', ''))) return WORD
  if (` ${words} `.includes(` ${q} `)) return name.includes(q) ? WORD : CALLED
  if (hasWord(words, q)) return RELATED
  if (q.length > 1 && name.includes(q)) return INSIDE
  return 0
}

/** For the names it belongs to that are typed in full, as long as something is left that means the item itself. */
function named(typed: string[], of: string[]): number {
  let left = typed
  let sum = 0
  of.forEach((name, i) => {
    const words = foldOnce(name).split(' ')
    if (!words.every((w) => left.includes(w))) return
    left = left.filter((t) => !words.includes(t))
    sum += i ? NAMED / 2 : NAMED
  })
  return left.length > 0 ? sum : 0
}

/** How well an item fits; 0 when it does not. Every word typed has to be somewhere in it. */
export function fit(query: string, item: Named): number {
  const q = fold(query)
  if (!q) return 0
  const near = nearness(q, foldOnce(item.name), item) - (item.far ? FAR : 0)
  const name = foldOnce(item.name)
  const words = foldOnce(item.words)
  const place = `${foldOnce(item.where)} ${foldOnce(item.within)}`
  const whole = called(q, name, words, item.is)
  const typed = q.split(' ')
  let sum = 0
  let own = false
  for (const w of typed) {
    const l = called(w, name, words, item.is)
    own ||= l > 0
    const at = l || (` ${place} `.includes(` ${w} `) ? PLACE + 50 : hasWord(place, w) ? PLACE : 0)
    if (!at) return whole && whole + near
    sum += at
  }
  if (item.part && !own) return 0
  return Math.max(whole, sum / typed.length + (item.of && typed.length > 1 ? named(typed, item.of) : 0)) + near
}

/** Nearer first; of two just as near, the one that is typed more completely. */
const nearness = (q: string, name: string, item: Named) => (item.near ?? 0) * 0.9 + 9 * Math.min(1, q.length / Math.max(1, name.length))

/** Its letters in order, from the beginning of a word and close together: "pg" for postgres, "sa" for storefront-api. */
function byLetters(q: string, name: string): boolean {
  const letters = q.replaceAll(' ', '')
  if (letters.length < 2) return false
  const initials = name.split(' ').map((w) => w[0]).join('')
  if (initials.includes(letters)) return true
  for (let start = 0; start < name.length; start++) {
    if (name[start] !== letters[0] || (start > 0 && name[start - 1] !== ' ')) continue
    let at = start
    let i = 1
    for (; i < letters.length; i++) {
      at = name.indexOf(letters[i], at + 1)
      if (at < 0) break
    }
    if (i === letters.length && at - start < letters.length * 3) return true
  }
  return false
}

/** The same but for one wrong, missing, doubled or swapped letter. */
export function oneSlip(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1) return false
  let i = 0
  while (i < a.length && a[i] === b[i]) i++
  const [restA, restB] = [a.slice(i + 1), b.slice(i + 1)]
  return restA === restB || restA === b.slice(i) || a.slice(i) === restB || (a[i] === b[i + 1] && a[i + 1] === b[i] && a.slice(i + 2) === b.slice(i + 2))
}

/** Every word typed is there, or begins like a word that is but for one slip: "postgers", "memroy". */
function bySlip(q: string, item: Named): boolean {
  const all = `${foldOnce(item.name)} ${foldOnce(item.words)} ${foldOnce(item.where)}`
  const words = all.split(' ')
  return q.split(' ').every(
    (w) => hasWord(all, w) || (w.length > 3 && words.some((n) => [w.length - 1, w.length, w.length + 1].some((k) => k <= n.length && oneSlip(w, n.slice(0, k))))),
  )
}

/** The items that fit, best first; equal ones keep the order they came in. Only when none does is there a guess. */
export function rank<T extends Named>(query: string, items: T[], most = 50): T[] {
  const q = fold(query)
  if (!q) return []
  const best = (score: (item: T) => number) =>
    items
      .map((item) => ({ item, score: score(item) }))
      .filter((s) => s.score > 0)
      .sort((a, b) => b.score - a.score)
      .slice(0, most)
      .map((s) => s.item)
  const guess = (does: (item: T) => boolean) => best((item) => (does(item) ? 1 + nearness(q, foldOnce(item.name), item) : 0))
  const found = best((item) => fit(query, item))
  if (found.length) return found
  const letters = guess((i) => byLetters(q, foldOnce(i.name)))
  return letters.length ? letters : guess((i) => bySlip(q, i))
}

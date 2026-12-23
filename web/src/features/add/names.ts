const ADJECTIVES = ['amber', 'brisk', 'calm', 'clever', 'crisp', 'gentle', 'golden', 'lively', 'lucky', 'mellow', 'quiet', 'sunny', 'swift', 'tidy', 'vivid', 'witty']
const NOUNS = ['harbor', 'meadow', 'orbit', 'pine', 'river', 'summit', 'canyon', 'comet', 'garden', 'lantern', 'maple', 'prairie', 'reef', 'willow', 'voyage', 'beacon']

const pick = (list: string[]) => list[Math.floor(Math.random() * list.length)]

/** A project nobody named: "calm-harbor". */
export const randomName = () => `${pick(ADJECTIVES)}-${pick(NOUNS)}`

/** The last part of a repository's address, or of the folder its app is in. */
export const codeName = ({ repo, rootDir }: { repo: string; rootDir?: string }) => (rootDir || repo).replace(/\/+$/, '').replace(/\.git$/, '').split('/').pop()!

/** An image's name without its registry, owner, tag and digest. */
export const imageName = (image: string) => image.split('@')[0].split('/').pop()!.split(':')[0]

/** The host a request goes to, without the dot that may end it. */
export const hostName = (url: string) => new URL(url).hostname.replace(/\.$/, '')

/** How long a service's name may be (serviceNameMax in internal/server/givennames.go). */
const LONGEST = 64

/** As much of a name as there is room for, without the dot or hyphen a cut can leave at its end. */
function cut(name: string, room: number): string {
  const all = [...name]
  return all.length > room ? all.slice(0, room).join('').replace(/[\s._-]+$/, '') : name
}

/**
 * The name, or the first one after it that is free: "api", "api-2"; "MySQL", "MySQL 2". Nobody typed it,
 * so one that is too long is cut: a load balancer's host name can be.
 */
export function freeName(name: string, taken: Iterable<string>): string {
  const used = new Set([...taken].map((t) => t.toLowerCase()))
  const join = /^[a-z0-9._-]+$/.test(name) ? '-' : ' '
  let free = cut(name, LONGEST)
  for (let n = 2; used.has(free.toLowerCase()); n++) {
    const end = `${join}${n}`
    free = cut(name, LONGEST - end.length) + end
  }
  return free
}

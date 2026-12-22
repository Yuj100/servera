const ADJECTIVES = ['amber', 'brisk', 'calm', 'clever', 'crisp', 'gentle', 'golden', 'lively', 'lucky', 'mellow', 'quiet', 'sunny', 'swift', 'tidy', 'vivid', 'witty']
const NOUNS = ['harbor', 'meadow', 'orbit', 'pine', 'river', 'summit', 'canyon', 'comet', 'garden', 'lantern', 'maple', 'prairie', 'reef', 'willow', 'voyage', 'beacon']

const pick = (list: string[]) => list[Math.floor(Math.random() * list.length)]

/** A project nobody named: "calm-harbor". */
export const randomName = () => `${pick(ADJECTIVES)}-${pick(NOUNS)}`

/** The last part of a repository's address, or of the folder its app is in. */
export const codeName = ({ repo, rootDir }: { repo: string; rootDir?: string }) => (rootDir || repo).replace(/\/+$/, '').replace(/\.git$/, '').split('/').pop()!

/** An image's name without its registry, owner, tag and digest. */
export const imageName = (image: string) => image.split('@')[0].split('/').pop()!.split(':')[0]

/** The name, or the first one after it that is free: "api", "api-2"; "MySQL", "MySQL 2". */
export function freeName(name: string, taken: Iterable<string>): string {
  const used = new Set([...taken].map((t) => t.toLowerCase()))
  const join = /^[a-z0-9._-]+$/.test(name) ? '-' : ' '
  let free = name
  for (let n = 2; used.has(free.toLowerCase()); n++) free = `${name}${join}${n}`
  return free
}

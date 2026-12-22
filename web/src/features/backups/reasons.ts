// Why a backup, a restore or an import failed, in words a person can act on. The server passes on what
// the database's own tools printed; what nobody has put into words yet stays as they wrote it.
import { sentence } from '@/lib/sentence'
import type { DatabaseEngine, RecoveryInfo } from '@/lib/types'
import { storageReason, withoutFiles } from '../settings/backups/problems'

type Known = Array<[RegExp, string | ((m: RegExpExecArray) => string)]>

/** The database itself, and the server it stands on. */
const HERE: Known = [
  [/no space left on device/i, 'The server’s disk is full. Make room on it, then try again.'],
  [/password authentication failed|access denied for user|authentication failed|WRONGPASS|NOAUTH/i, 'The database refuses the password in its variables: it was changed in only one of the two places.'],
  [/system is starting up/i, 'The database was still starting.'],
  [/system is shutting down/i, 'The database was stopping.'],
  [/system is in recovery mode/i, 'The database had crashed and was recovering.'],
  [/no such container|container \S+ is not running/i, 'It was stopped or deployed again meanwhile.'],
  [/connection refused|can't connect to|could not connect/i, 'The database did not answer.'],
  [/extension "([^"]+)" is not available|could not access file "(?:\$libdir\/)?([^"]+)"/i, (m) => `The extension ${m[1] ?? m[2]} is missing in the database’s image.`],
  [/exit(?:ed with code)? 137\b/i, 'It was stopped from outside, most likely for lack of memory.'],
  [/dump produced no data/i, 'It came out empty.'],
  [/deadline exceeded/i, 'It took too long and was stopped.'],
  [/^node is offline$/i, 'Its server is offline.'],
]

/** The database elsewhere that an import reads from. While it cannot be read, nothing here changes. */
const THERE: Known = [
  [/translate host name "([^"]+)"|server host '([^']+)'|lookup (\S+?)(?: on \S+)?: no such host| at (\S+):\d+: name (?:does not resolve|or service not known)/i, (m) => `There is no server named ${m.slice(1).find(Boolean)}.`],
  [/password authentication failed|access denied for user|authentication failed|WRONGPASS|NOAUTH/i, 'The other database refuses this user or password.'],
  [/database "([^"]+)" does not exist/i, (m) => `There is no database named ${m[1]} there.`],
  [/server version: (\d+)[^;]*; pg_dump version: (\d+)/i, (m) => `The other database is PostgreSQL ${m[1]}, this one ${m[2]}. It can only be copied into one that is as new.`],
  [/connection refused|can't connect to .*\((?:61|111)\)/i, 'The other database refuses the connection. Check its address and its port.'],
  [/time(?:d )?out|deadline exceeded|no route to host|network is unreachable|can't connect to|could not connect/i, 'The other database does not answer. Check its address, and that it lets this server in.'],
]

function find(known: Known, text: string): string | undefined {
  for (const [is, says] of known) {
    const m = is.exec(text)
    if (m) return typeof says === 'function' ? says(m) : says
  }
  return undefined
}

/** What wraps a tool's own words: how it was called, and the number it ended with. */
const bare = (text: string) => text.replace(/^(?:(?:(?:dump|restore|the archiver) exited with code \d+|restore failed|exit \d+|pg_\w+: error): *)+/i, '')

/** Why something failed. */
export function reasonOf(text: string): string {
  // MySQL's log is read like a backup, file by file.
  const error = text.trim().replace(/^replay the binary log: \S+\.\d+: the backup's (file|copy)/, (_, what) => (what === 'file' ? 'a file of the log' : "the log's copy"))
  const [, before, answer] = /^(.*elsewhere (?:could not|cannot) be read: )([^]+)$/.exec(error) ?? []
  if (answer) return sentence(before + storageReason(answer).replace(/^The storage/, 'the storage'))
  return find(HERE, error) ?? (sentence(withoutFiles(bare(error))) || 'The server gave no reason.')
}

/** The safety backup, or the first look at the other database, failed: nothing was touched. */
const UNTOUCHED = /^(nothing was changed|safety backup failed, nothing was copied|safety backup before restore failed, restore aborted|the backup of the current contents failed, so nothing was restored): /

/** Why data was not brought back, and whether what was there is certainly as it was. */
export function restoreFailure(kind: NonNullable<RecoveryInfo['restore']>['kind'], error: string): { reason: string; unchanged: boolean } {
  const [begins, what] = UNTOUCHED.exec(error) ?? []
  const text = begins ? error.slice(begins.length) : error
  if (what && what !== 'nothing was changed') return { reason: `What it holds now could not be backed up first. ${reasonOf(text)}`, unchanged: true }
  // Its own address is this one's: what failed there is on the side that is written to.
  const there = kind === 'import' && !/"127\.0\.0\.1"/.test(text) ? find(THERE, text) : undefined
  return { reason: there ?? reasonOf(text), unchanged: !!begins || !!there }
}

const SCHEMES: Record<DatabaseEngine, string[]> = { postgres: ['postgresql', 'postgres'], mysql: ['mysql', 'mariadb'], mongo: ['mongodb', 'mongodb+srv'], redis: ['redis', 'rediss', 'valkey'] }

/** What is wrong with the address of a database to import from, where that can be seen before it is asked. */
export function addressProblem(address: string, engine: DatabaseEngine, railway?: string): string | undefined {
  const [, scheme, rest] = /^([a-z+]+):\/\/(.+)$/.exec(address) ?? []
  if (!scheme || !SCHEMES[engine].includes(scheme)) return `It begins with ${SCHEMES[engine][0]}://`
  const host = /^(?:[^/?#]*@)?(\[[^\]]*\]|[^:/?#,]*)/.exec(rest)?.[1] ?? ''
  if (!host) return 'It names no server'
  if (/^(localhost|127\.[\d.]+|\[::1\])$/i.test(host)) return `${host} is this database itself: enter an address its server can reach`
  if (/\.railway\.internal$/i.test(host)) return `${host} only works inside Railway${railway ? `: use ${railway}` : ''}`
  return undefined
}

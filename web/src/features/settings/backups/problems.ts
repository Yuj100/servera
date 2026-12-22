// What a storage elsewhere answers when it does not take a copy, in words a person can act on.
import type { ChannelProblem } from '@/lib/types'

const KNOWN: Array<[RegExp, ChannelProblem | ((m: RegExpExecArray) => ChannelProblem)]> = [
  [/does not match the pinned key/i, { summary: 'It shows another identity than the one you trusted', fix: 'If it was reinstalled or moved, that is why. Otherwise somebody else may be answering for it.' }],
  [/no key found|passphrase protected|cannot decode|private key: /i, { summary: 'The private key cannot be read', fix: 'Paste all of it, in OpenSSH or PEM form and without a passphrase.' }],
  [/unable to authenticate/i, { summary: 'It refuses this user or password', fix: 'Check both. A private key has to be known there first.' }],
  [/no such host|server misbehaving/i, { summary: 'There is no server with this name', fix: 'Check how it is written.' }],
  [/connection refused/i, { summary: 'It refuses the connection', fix: 'Check that it is switched on there, and the port.' }],
  [/i\/o timeout|deadline exceeded|no route to host|network is unreachable/i, { summary: 'It does not answer', fix: 'Check the address, and that it lets this server in.' }],
  [/region '[^']*' is wrong; expecting '([^']+)'/i, (m) => ({ summary: `The bucket is in ${m[1]}`, fix: 'Enter that as its region.' })],
  [/bucket does not exist|NoSuchBucket/i, { summary: 'There is no bucket with this name', fix: 'Create it there first, or check its name and region.' }],
  [/access key id you provided does not exist|InvalidAccessKeyId/i, { summary: 'It does not know this access key', fix: 'Check it, and that it has not been deleted there.' }],
  [/signature we calculated does not match|SignatureDoesNotMatch/i, { summary: 'The secret key is not the one of this access key', fix: 'Enter it again.' }],
  [/access denied|AccessDenied/i, { summary: 'The key may not use this bucket', fix: 'It has to read, write, list and delete there.' }],
  [/permission denied/i, { summary: 'The user may not write to this folder', fix: 'Choose another one under Advanced, or let the user write there.' }],
  [/no space left|quota/i, { summary: 'It is full', fix: 'Make room there, or keep backups for fewer days.' }],
  [/reduce your request rate|slow ?down|service unavailable|too many requests/i, { summary: 'It is too busy right now' }],
  [/HTTP response to HTTPS client/i, { summary: 'It does not speak HTTPS', fix: 'Turn on Plain HTTP under Advanced if it stands on your own network. The access key then travels in the open.' }],
  [/x509|certificate/i, { summary: 'Its certificate is not valid', fix: 'Check the address: the certificate has to be for it.' }],
]

/** The known ones; undefined for an answer nobody has put into words yet. */
export function storageProblem(answer: string): ChannelProblem | undefined {
  for (const [is, says] of KNOWN) {
    const m = is.exec(answer)
    if (m) return typeof says === 'function' ? says(m) : says
  }
  return undefined
}

/** It was asked over HTTPS and answered without. */
export const speaksPlain = (answer: string) => /HTTP response to HTTPS client/i.test(answer)

/** The answer itself, without what Servera says before it. */
export const answerOf = (message: string): string => message.replace(/^(the target did not pass the write\/read test|could not read the server's host key): /i, '')

/** An error without the names of the files a storage was asked for: they say nothing to a person. */
export const withoutFiles = (error: string): string => error.replace(/^(upload \S+|binlog\.\d+): /i, '').replace(/\b(s3|sftp) (put|get|open) \S+: /gi, '')

/** What is wrong, where the storage has not been named: "The storage does not answer". */
export const storageFault = (answer: string): string => storageProblem(answer)?.summary.replace(/^It /, 'The storage ').replace(/^Its /, 'The storage’s ') ?? withoutFiles(answer)

/** The same with what to do about it. */
export function storageReason(answer: string): string {
  const known = storageProblem(answer)
  return known ? `${storageFault(answer)}. ${known.fix ?? ''}`.trim() : storageFault(answer)
}

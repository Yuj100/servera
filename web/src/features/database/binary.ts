import { bytes } from '@/lib/format'

// What the first bytes of a file say it is.
const MARKS: Array<[hex: string, name: string, ending: string, image?: string]> = [
  ['89504e470d0a1a0a', 'PNG image', 'png', 'image/png'],
  ['ffd8ff', 'JPEG image', 'jpg', 'image/jpeg'],
  ['47494638', 'GIF image', 'gif', 'image/gif'],
  ['25504446', 'PDF', 'pdf'],
  ['504b0304', 'ZIP archive', 'zip'],
  ['1f8b', 'gzip archive', 'gz'],
  ['4f676753', 'Ogg audio', 'ogg'],
  ['494433', 'MP3 audio', 'mp3'],
  ['53514c69746520666f726d6174', 'SQLite database', 'sqlite'],
]
const WEBP: (typeof MARKS)[number] = ['', 'WebP image', 'webp', 'image/webp']

/** Up to this many bytes a value is an id or a hash, which people read as hex. */
const SHORT = 32

const HEX = /^(?:\\x|0x)([0-9a-f]*)$/i

export interface Binary {
  /** "PNG image · 24 KB", or "Binary · 1.2 MB". */
  text: string
  /** What a file of it is called at its end. */
  ending: string
  /** Set for a picture a browser can show. */
  image?: string
}

/**
 * What a binary value is, in words, from the hex a database writes it in; null for one short enough to
 * be read as hex. A value that was cut has no size to tell.
 */
export function describeBinary(value: string, cut = false): Binary | null {
  const hex = HEX.exec(value)?.[1]
  if (hex === undefined) return null
  const size = hex.length / 2
  if (!cut && size <= SHORT) return null
  const [, name, ending, image] = (/^52494646.{8}57454250/i.test(hex) ? WEBP : MARKS.find(([m]) => hex.toLowerCase().startsWith(m))) ?? ['', 'Binary', 'bin']
  return { text: cut ? name : `${name} · ${bytes(size)}`, ending, image }
}

/** The bytes themselves, to show a picture or save a file. */
export function bytesOf(value: string): Blob {
  const hex = HEX.exec(value)?.[1] ?? ''
  const raw = new Uint8Array(hex.length / 2)
  for (let i = 0; i < raw.length; i++) raw[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16)
  return new Blob([raw])
}

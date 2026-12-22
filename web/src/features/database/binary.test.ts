import { expect, test } from 'vitest'
import { bytesOf, describeBinary } from './binary'

const png = '89504e470d0a1a0a' + '00'.repeat(1016)

test('says what a binary value is instead of writing it out', () => {
  expect(describeBinary(`\\x${png}`)?.text).toBe('PNG image · 1 KB')
  expect(describeBinary(`0x${png}`)?.image).toBe('image/png')
  expect(describeBinary(`\\x${'ab'.repeat(2048)}`)).toEqual({ text: 'Binary · 2 KB', ending: 'bin', image: undefined })
  expect(describeBinary(`\\x25504446${'00'.repeat(100)}`)?.text).toBe('PDF · 104 B')
  expect(describeBinary(`\\x52494646aabbccdd57454250${'00'.repeat(100)}`)?.text).toBe('WebP image · 112 B')
})

test('tells no size it does not know', () => {
  expect(describeBinary(`\\x${png}`, true)).toMatchObject({ text: 'PNG image' })
})

test('gives the bytes back for a file', async () => {
  expect([...new Uint8Array(await bytesOf('\\x00ff10').arrayBuffer())]).toEqual([0, 255, 16])
})

test('leaves ids, hashes and everything else as they are', () => {
  expect(describeBinary('\\x9f86d081884c7d659a2feaa0c55ad015')).toBeNull()
  expect(describeBinary('plain text')).toBeNull()
  expect(describeBinary('')).toBeNull()
})

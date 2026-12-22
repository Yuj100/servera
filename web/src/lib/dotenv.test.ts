import { describe, expect, test } from 'vitest'
import { isValidKey, parseDotenv, pastedEnv, toDotenv } from './dotenv'

const read = (text: string) => parseDotenv(text).values

describe('parseDotenv', () => {
  test('reads names and values, comments and export', () => {
    expect(parseDotenv('# settings\nPORT=3000\nexport NODE_ENV=production # not test\n\nEMPTY=\n')).toEqual({
      values: { PORT: '3000', NODE_ENV: 'production', EMPTY: '' },
      errors: [],
    })
  })

  test('keeps a # that belongs to the value', () => {
    expect(read('COLOR=#fff\nURL=https://a.b/#top\nPASS="a # b" # why')).toEqual({ COLOR: '#fff', URL: 'https://a.b/#top', PASS: 'a # b' })
    expect(read('EMPTY= # not set\nWORDS=a b # two')).toEqual({ EMPTY: '', WORDS: 'a b' })
  })

  test('reads escapes only between double quotes, each once', () => {
    expect(read(String.raw`A="C:\\new\\table"`)).toEqual({ A: String.raw`C:\new\table` })
    expect(read(String.raw`A="one\ntwo \"three\""`)).toEqual({ A: 'one\ntwo "three"' })
    expect(read(String.raw`A='C:\new'`)).toEqual({ A: String.raw`C:\new` })
    expect(read(String.raw`A="\d+"`)).toEqual({ A: String.raw`\d+` })
  })

  test('reads a value over several lines, with the spaces it has', () => {
    const key = '-----BEGIN KEY-----\n  abc==\ndef\n-----END KEY-----'
    expect(parseDotenv(`KEY="${key}" # the key\nNEXT=1`)).toEqual({ values: { KEY: key, NEXT: '1' }, errors: [] })
    expect(read(`KEY='${key}'\nNEXT=1`)).toEqual({ KEY: key, NEXT: '1' })
  })

  test('says which line it could not read, and reads the rest', () => {
    const env = parseDotenv('A=1\nnonsense\n2B=x\nC="open\nD=4')
    expect(env.values).toEqual({ A: '1', D: '4' })
    expect(env.errors.map((e) => e.line)).toEqual([2, 3, 4])
    expect(parseDotenv('\nA="x\ny" z').errors).toEqual([{ line: 3, why: 'text after the closing quote of A' }])
  })

  test('takes any line ending', () => {
    expect(read('\uFEFFA=1\r\nB=2\rC=3')).toEqual({ A: '1', B: '2', C: '3' })
  })
})

test('writes what it reads back the same', () => {
  const values = {
    PLAIN: 'value',
    EMPTY: '',
    SPACES: '  a  b  ',
    HASH: '#1',
    JSON: '{"a": "b", "c": [1, 2]}',
    WINDOWS: String.raw`C:\new\table`,
    LINES: 'one\ntwo\r\nthree',
    QUOTES: `it's "so" \\ here`,
    BACKTICK: '`x`',
    REF: '${{Postgres.DATABASE_URL}}?ssl=true',
    TAB: 'a\tb',
  }
  expect(parseDotenv(toDotenv(values))).toEqual({ values, errors: [] })
  expect(toDotenv({ B: '1', A: '{"x":1}' })).toBe(`A='{"x":1}'\nB=1`)
})

test('knows a name from what cannot be one', () => {
  expect(isValidKey('DATABASE_URL')).toBe(true)
  expect(isValidKey('_x1')).toBe(true)
  expect(isValidKey('1A')).toBe(false)
  expect(isValidKey('A-B')).toBe(false)
  expect(isValidKey('')).toBe(false)
  expect(isValidKey('A'.repeat(257))).toBe(false)
})

describe('a paste', () => {
  test('of .env text is variables', () => {
    expect(pastedEnv('A=1\nB=2')?.values).toEqual({ A: '1', B: '2' })
    expect(pastedEnv('API_URL=https://a.b/c?d=e')?.values).toEqual({ API_URL: 'https://a.b/c?d=e' })
    expect(pastedEnv('A=1\nnot a line\nB=2')?.errors).toHaveLength(1)
  })

  test('of anything else is not', () => {
    expect(pastedEnv('-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\nBKcwggSjAgEAAoIBAQC7VJTUt9Us8cKj==\n-----END PRIVATE KEY-----')).toBeNull()
    expect(pastedEnv('https://example.com/?a=1&b=2')).toBeNull()
    expect(pastedEnv('const a = 1')).toBeNull()
    expect(pastedEnv('hello there')).toBeNull()
    expect(pastedEnv('c2VjcmV0cw==')).toBeNull()
    expect(pastedEnv('dGhlIHNlY3JldCBrZXk=\n')).toBeNull()
    expect(pastedEnv('')).toBeNull()
  })
})

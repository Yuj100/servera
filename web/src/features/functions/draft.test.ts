import { describe, expect, it } from 'vitest'
import { changeTo, entryOf, pathProblem, realEdits, withEdits } from './draft'

const saved = [
  { path: 'lib/db.ts', content: 'db' },
  { path: 'index.ts', content: 'a' },
  { path: 'package.json', content: '{}' },
]
const paths = (f: Array<{ path: string }>) => f.map((x) => x.path)

describe('withEdits', () => {
  it('starts with the file the function starts from', () => {
    expect(paths(withEdits(saved, {}))).toEqual(['index.ts', 'lib/db.ts', 'package.json'])
    expect(entryOf(saved)).toBe('index.ts')
  })
  it('has what was written, added and removed', () => {
    const files = withEdits(saved, { 'index.ts': 'b', 'lib/db.ts': null, 'a.ts': '' })
    expect(files).toEqual([
      { path: 'index.ts', content: 'b' },
      { path: 'a.ts', content: '' },
      { path: 'package.json', content: '{}' },
    ])
  })
})

describe('realEdits', () => {
  it('counts an edit, a new file and a removed one', () => {
    const edits = { 'index.ts': 'b', 'a.ts': '', 'lib/db.ts': null }
    expect(realEdits(saved, edits)).toEqual(edits)
  })
  it('does not count what was taken back', () => {
    expect(realEdits(saved, { 'index.ts': 'a', 'never.ts': null })).toEqual({})
  })
})

describe('changeTo', () => {
  const made = (a: string, b: string) => {
    const { from, to, insert } = changeTo(a, b)
    return a.slice(0, from) + insert + a.slice(to)
  }
  it('touches only what differs', () => {
    expect(changeTo('let a = 1\nend', 'let a = 23\nend')).toEqual({ from: 8, to: 9, insert: '23' })
    expect(changeTo('ab', 'ab')).toEqual({ from: 2, to: 2, insert: '' })
  })
  it('makes the one of the other', () => {
    for (const [a, b] of [['', 'x'], ['x', ''], ['aa', 'aaa'], ['aaa', 'aa'], ['abcabc', 'abc'], ['one', 'two']]) expect(made(a, b)).toBe(b)
  })
})

describe('pathProblem', () => {
  it('takes what the server takes', () => {
    for (const p of ['lib/db.ts', 'a/b/c/d.py', '_x', 'package.json']) expect(pathProblem(p, ['index.ts'])).toBe('')
  })
  it('says why not', () => {
    expect(pathProblem('Index.ts', ['index.ts'])).toMatch(/with this name/)
    expect(pathProblem('lib', ['lib/db.ts'])).toMatch(/same name/)
    expect(pathProblem('index.ts/a', ['index.ts'])).toMatch(/same name/)
    expect(pathProblem('a/b/c/d/e.ts', [])).toMatch(/three folders/)
    for (const p of ['.env', 'a b', 'a//b', '../a', 'é.ts', '']) expect(pathProblem(p, [])).toMatch(/letters/)
  })
})

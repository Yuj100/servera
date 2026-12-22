import { describe, expect, it } from 'vitest'
import { isReport, sequence, withCtrl } from './terminalKeys'

describe('the keys a touch screen does not have', () => {
  it('sends the arrows as the program asked for them', () => {
    expect(sequence('up')).toBe('\x1b[A')
    expect(sequence('up', { application: true })).toBe('\x1bOA')
    expect(sequence('left', { ctrl: true, application: true })).toBe('\x1b[1;5D')
    expect(sequence('esc')).toBe('\x1b')
    expect(sequence('tab', { ctrl: true })).toBe('\t')
  })

  it('makes a control character of a letter, whatever its case', () => {
    expect(withCtrl('c')).toBe('\x03')
    expect(withCtrl('C')).toBe('\x03')
    expect(withCtrl('d')).toBe('\x04')
    expect(withCtrl('[')).toBe('\x1b')
    expect(withCtrl(' ')).toBe('\0')
  })

  it('leaves alone what no control character belongs to', () => {
    for (const typed of ['1', '.', 'ç', '\r', '\x1b[A', 'pasted text']) expect(withCtrl(typed)).toBe(typed)
  })

  it('tells what the terminal answers by itself from what is typed', () => {
    for (const d of ['\x1b[12;40R', '\x1b[?1;2c', '\x1b[>0;276;0c', '\x1b[0n', '\x1b[I']) expect(isReport(d)).toBe(true)
    for (const d of ['c', 'R', '\x1b', '\x1b[A', '\x1b[1;5C', '\x1bOA']) expect(isReport(d)).toBe(false)
  })
})

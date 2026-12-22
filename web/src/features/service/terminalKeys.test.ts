import { describe, expect, it } from 'vitest'
import { sequence, withCtrl } from './terminalKeys'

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
})

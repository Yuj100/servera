import { describe, expect, it } from 'vitest'
import { oneAtATime } from './useEdits'

describe('oneAtATime', () => {
  const soon = () => new Promise((r) => setTimeout(r))

  it('waits for what was sent for the same name, and for nothing else', async () => {
    const inTurn = oneAtATime()
    const sent: string[] = []
    let answer = () => {}
    const first = inTurn(['A', 'B'], () => {
      sent.push('A and B')
      return new Promise<void>((r) => (answer = r))
    })
    const second = inTurn(['B'], async () => void sent.push('B again'))
    const other = inTurn(['C'], async () => void sent.push('C'))
    await soon()
    expect(sent).toEqual(['A and B', 'C'])
    answer()
    await Promise.all([first, second, other])
    expect(sent).toEqual(['A and B', 'C', 'B again'])
  })

  it('goes on after one that failed, and tells who sent that', async () => {
    const inTurn = oneAtATime()
    const failed = inTurn(['A'], () => Promise.reject(new Error('no')))
    const next = inTurn(['A'], () => Promise.resolve('yes'))
    await expect(failed).rejects.toThrow('no')
    await expect(next).resolves.toBe('yes')
  })
})

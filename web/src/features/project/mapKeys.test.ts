import { describe, expect, it } from 'vitest'
import { cardTowards, readingOrder } from './mapKeys'

// web above api and worker, the databases below them, as Arrange puts them.
const cards = [
  { id: 'postgres', x: 0, y: 460 },
  { id: 'redis', x: 340, y: 460 },
  { id: 'worker', x: 510, y: 230 },
  { id: 'api', x: 170, y: 230 },
  { id: 'web', x: 170, y: 0 },
]
const from = (id: string, key: string) => cardTowards(cards, id, key)

describe('the map without a mouse', () => {
  it('is read row by row, a card a little lower than its neighbour included', () => {
    expect(readingOrder(cards).map((c) => c.id)).toEqual(['web', 'api', 'worker', 'postgres', 'redis'])
    expect(readingOrder([{ id: 'b', x: 340, y: 0 }, { id: 'a', x: 0, y: 20 }, { id: 'c', x: 0, y: 80 }]).map((c) => c.id)).toEqual(['a', 'b', 'c'])
  })

  it('goes to the card that stands that way', () => {
    expect(from('web', 'ArrowDown')).toBe('api')
    expect(from('api', 'ArrowRight')).toBe('worker')
    expect(from('worker', 'ArrowDown')).toBe('redis')
    expect(from('redis', 'ArrowLeft')).toBe('postgres')
    expect(from('postgres', 'ArrowUp')).toBe('api')
  })

  it('takes the left one of two that stand equally near', () => {
    expect(from('api', 'ArrowDown')).toBe('postgres')
  })

  it('stays where nothing stands that way', () => {
    expect(from('web', 'ArrowUp')).toBeUndefined()
    expect(from('web', 'ArrowLeft')).toBeUndefined() // postgres is far below, not beside it
    expect(from('gone', 'ArrowDown')).toBeUndefined()
    expect(from('web', 'Tab')).toBeUndefined()
  })

  it('reaches every card of a crooked map with the arrows', () => {
    const map = Array.from({ length: 40 }, (_, i) => ({ id: String(i), x: (i % 7) * 340 + (Math.floor(i / 7) % 2) * 170, y: Math.floor(i / 7) * 260 }))
    const seen = new Set(['0'])
    const next = ['0']
    while (next.length) {
      const at = next.pop()!
      for (const key of ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown']) {
        const to = cardTowards(map, at, key)
        if (to && !seen.has(to)) {
          seen.add(to)
          next.push(to)
        }
      }
    }
    expect(seen.size).toBe(40)
  })
})

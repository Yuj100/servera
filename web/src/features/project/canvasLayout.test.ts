import { describe, expect, it } from 'vitest'
import { freePlaces, layoutPositions, restingPlace } from './canvasLayout'

const at = (id: string, canvasX: number, canvasY: number) => ({ service: { id, canvasX, canvasY } })

describe('where cards stand', () => {
  it('leaves placed cards where they are', () => {
    expect([...layoutPositions([at('a', 0, 0), at('b', 340, 40)]).values()]).toEqual([{ x: 0, y: 0 }, { x: 340, y: 40 }])
  })

  it('spreads cards that were never placed', () => {
    const spots = [...layoutPositions([at('a', 0, 0), at('b', 0, 0), at('c', 0, 0)]).values()]
    expect(new Set(spots.map((p) => `${p.x}:${p.y}`)).size).toBe(3)
  })

  it('moves the lower of two that overlap down by whole dots', () => {
    expect(layoutPositions([at('a', 0, 0), at('b', 100, 60)]).get('b')).toEqual({ x: 100, y: 140 })
  })
})

describe('a card that is let go', () => {
  it('stays where there is room', () => {
    expect(restingPlace({ x: 40, y: 20 }, [{ x: 340, y: 20 }])).toEqual({ x: 40, y: 20 })
  })

  it('settles beside the card it was dropped on, at the nearest side', () => {
    expect(restingPlace({ x: 200, y: 0 }, [{ x: 0, y: 0 }])).toEqual({ x: 300, y: 0 })
    expect(restingPlace({ x: 0, y: -100 }, [{ x: 0, y: 0 }])).toEqual({ x: 0, y: -140 })
  })

  it('finds the gap between several', () => {
    const p = restingPlace({ x: 20, y: 20 }, [{ x: 0, y: 0 }, { x: 0, y: 140 }, { x: 300, y: 0 }])
    expect(p).toEqual({ x: 20, y: -140 })
  })
})

describe('where new services go', () => {
  it('beside what is there, and on a new line after four', () => {
    expect(freePlaces([], 5)).toEqual([{ x: 0, y: 0 }, { x: 360, y: 0 }, { x: 720, y: 0 }, { x: 1080, y: 0 }, { x: 0, y: 180 }])
    expect(freePlaces([at('a', 0, 0), at('b', 360, 0)], 1)).toEqual([{ x: 720, y: 0 }])
  })

  it('into the gaps of a map that is wider, never under a card that was moved', () => {
    const wide = [at('a', -400, 60), at('b', -40, 60), at('c', 900, 60), at('d', 1500, 100)]
    const [first, second] = freePlaces(wide, 2)
    expect(first).toEqual({ x: 320, y: 60 })
    expect(second).toEqual({ x: -400, y: 240 })
  })
})

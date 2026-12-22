import { describe, expect, it } from 'vitest'
import { AWAY, distanceOf } from './mapView'

describe('distanceOf', () => {
  it('says less the further away the map is', () => {
    expect([2, 1, 0.8].map(distanceOf)).toEqual(['near', 'near', 'near'])
    expect([0.79, 0.55].map(distanceOf)).toEqual(['middle', 'middle'])
    expect([0.54, 0.42].map(distanceOf)).toEqual(['far', 'far'])
    expect([0.41, AWAY].map(distanceOf)).toEqual(['further', 'further'])
    expect([0.29, 0.22].map(distanceOf)).toEqual(['names', 'names'])
    expect([0.21, 0.05].map(distanceOf)).toEqual(['away', 'away'])
  })
})

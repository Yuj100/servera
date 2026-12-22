import { expect, test } from 'vitest'
import { initialsOf } from './initials'

test('takes the first letters of a name, and the first of an address', () => {
  expect(['Ada Mercer', 'ada', 'ada.mercer@acme.example', 'Jean-Luc van Dam', '  ', 'şule öz'].map(initialsOf)).toEqual(['AM', 'A', 'A', 'JL', '?', 'ŞÖ'])
})

test('takes a letter whole, however it is written', () => {
  // An accent of its own, and what takes two code units.
  expect(initialsOf('Élodie Roux')).toBe('ÉR')
  expect(initialsOf('𝒜da')).toBe('𝒜')
})

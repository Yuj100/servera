const letters = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
const first = (word: string) => [...letters.segment(word)][0]?.segment ?? ''

/** What stands for somebody without a picture: an address gives its first letter, a name those of its first two words. */
export function initialsOf(name: string): string {
  const words = name.includes('@') ? [name.trim()] : name.trim().split(/[\s._-]+/).filter(Boolean)
  return words.slice(0, 2).map(first).join('').toLocaleUpperCase('en-GB') || '?'
}

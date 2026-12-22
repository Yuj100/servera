// What was typed and what things are called, made alike before they are compared.

/** Small letters without accents, words apart: "Storefront-API" and "storefront api" are one name. */
export function fold(text: string): string {
  return text
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[ıßøæœðþł]/g, (c) => FOLDED[c])
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()
}
const FOLDED: Record<string, string> = { ı: 'i', ß: 'ss', ø: 'o', æ: 'ae', œ: 'oe', ð: 'd', þ: 'th', ł: 'l' }

/** The same but for one wrong, missing, doubled or swapped letter. */
export function oneSlip(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1) return false
  let i = 0
  while (i < a.length && a[i] === b[i]) i++
  const [restA, restB] = [a.slice(i + 1), b.slice(i + 1)]
  return restA === restB || restA === b.slice(i) || a.slice(i) === restB || (a[i] === b[i + 1] && a[i + 1] === b[i] && a.slice(i + 2) === b.slice(i + 2))
}

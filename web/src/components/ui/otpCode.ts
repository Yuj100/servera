/**
 * The code in what a field holds: its digits, or its letters and digits in capitals, up to `length`. A
 * refused code that fills the field is typed over: what comes after it begins a new one.
 */
export function otpCode(typed: string, { length, letters = false, refused = false }: { length: number; letters?: boolean; refused?: boolean }) {
  const now = refused && typed.length > length ? typed.slice(length) : typed
  return (letters ? now.toUpperCase().replace(/[^A-Z0-9]/g, '') : now.replace(/\D/g, '')).slice(0, length)
}

import type { Kind } from './columns'

export interface GridColumn {
  name: string
  type?: string
  kind: Kind
  /** Numbers stand at the end of their column. */
  end?: boolean
}

export interface GridRow {
  id: string
  /** A value, NULL, or undefined where the row has none (a field a document leaves out). */
  cells: ReadonlyArray<string | null | undefined>
  /** Columns whose value the server shortened. */
  cut?: ReadonlySet<number>
  /** Columns that hold a change which is not applied yet. */
  changed?: ReadonlySet<number>
  state?: 'new' | 'removed'
  /** What stands where there is no value: "default", "required". */
  blank?: ReadonlyArray<string>
}

/** A cell; with `to`, the whole rows from `row` to there. Row -1 is the header. */
export interface Spot {
  row: number
  col: number
  to?: number
}

/** The rows a spot covers, first and last. */
export const spanOf = (s: Spot): [number, number] => [Math.min(s.row, s.to ?? s.row), Math.max(s.row, s.to ?? s.row)]

export interface GridEditing {
  can: (row: number, col: number) => boolean
  set: (row: number, col: number, value: string | null) => void
  nullable: (col: number) => boolean
  /** The values there are to choose from: an enum's, or true and false. */
  choices: (col: number) => string[] | undefined
  /** Takes rows out, or keeps them after all. */
  remove: (span: [number, number]) => void
  /** Puts the values a sheet copied over the cells from there on. */
  paste: (from: { row: number; col: number } | null, sheet: string[][]) => void
}

export interface GridHandle {
  /** Goes to a cell and, when asked, starts changing it. */
  select: (spot: Spot, edit?: boolean) => void
  focus: () => void
}

/** Browsers stop laying out a page at about 17 million pixels: this many rows stay well under it. */
export const MOST_ROWS = 380_000

/** Where each column begins, after what stands before the first. */
export function offsets(widths: number[], start: number): number[] {
  const at: number[] = []
  let x = start
  for (const w of widths) {
    at.push(x)
    x += w
  }
  return at
}

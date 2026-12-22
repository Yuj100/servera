import type { DBFilter } from '@/lib/types'
import type { Kind } from './columns'

export type Op = DBFilter['op']

export interface Sort {
  column: string
  desc: boolean
}

const EMPTY: Op[] = ['null', 'notnull']

/** What can be asked of a column, the likeliest first. */
export function conditions(kind: Kind): Op[] {
  switch (kind) {
    case 'binary':
      return EMPTY
    case 'number':
      return ['eq', 'gt', 'lt', 'neq', 'contains', ...EMPTY]
    case 'time':
      return ['gt', 'lt', 'contains', 'eq', 'neq', ...EMPTY]
    case 'boolean':
    case 'choice':
      return ['eq', 'neq', ...EMPTY]
    case 'other':
      return ['eq', 'contains', 'neq', 'gt', 'lt', ...EMPTY]
    default:
      return ['contains', 'eq', 'neq', 'gt', 'lt', ...EMPTY]
  }
}

export const needsValue = (op: Op) => op !== 'null' && op !== 'notnull'

export function conditionWord(op: Op, kind: Kind): string {
  switch (op) {
    case 'eq':
      return 'is'
    case 'neq':
      return 'is not'
    case 'contains':
      return 'contains'
    case 'gt':
      return kind === 'time' ? 'is after' : 'is more than'
    case 'lt':
      return kind === 'time' ? 'is before' : 'is less than'
    case 'null':
      return 'is NULL'
    case 'notnull':
      return 'is not NULL'
  }
}

/** The filter for rows that hold the same value in this column. */
export const sameValue = (column: string, value: string | null): DBFilter => (value === null ? { c: column, op: 'null' } : { c: column, op: 'eq', v: value })

/** Another condition on the same column and of the same kind takes the first one's place. */
export function withFilter(filters: DBFilter[], next: DBFilter, instead?: number): DBFilter[] {
  if (instead !== undefined && filters[instead]) return filters.map((f, i) => (i === instead ? next : f))
  const same = filters.findIndex((f) => f.c === next.c && f.op === next.op)
  return same < 0 ? [...filters, next] : filters.map((f, i) => (i === same ? next : f))
}

import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { DBResultSet } from '@/lib/types'

/*
 * What a database's tables are made of, read once from its own catalog: the names the editor
 * completes, the values an enum takes, and which column holds another table's key.
 */

export interface Catalog {
  /** Column names by table ("public.orders"), in the table's order. */
  columns: Map<string, string[]>
  /** An enum's values by its type's name. */
  choices: Map<string, string[]>
  /** Where a column leads, by "public.orders.customer_id". */
  refs: Map<string, { table: string; column: string }>
}

const POSTGRES = `select kind, a, b, c, d from (
  select 'column' kind, n.nspname || '.' || t.relname a, x.attname::text b, '' c, '' d, x.attnum::float8 pos
  from pg_attribute x join pg_class t on t.oid = x.attrelid join pg_namespace n on n.oid = t.relnamespace
  where x.attnum > 0 and not x.attisdropped and t.relkind in ('r', 'p', 'v', 'm', 'f')
    and n.nspname <> 'information_schema' and n.nspname !~ '^pg_'
  union all
  select 'choice', format_type(e.enumtypid, null), e.enumlabel::text, '', '', e.enumsortorder from pg_enum e
  union all
  select 'ref', n.nspname || '.' || t.relname, x.attname::text, rn.nspname || '.' || rt.relname, rx.attname::text, 0
  from pg_constraint k
  join pg_class t on t.oid = k.conrelid join pg_namespace n on n.oid = t.relnamespace
  join pg_attribute x on x.attrelid = k.conrelid and x.attnum = k.conkey[1]
  join pg_class rt on rt.oid = k.confrelid join pg_namespace rn on rn.oid = rt.relnamespace
  join pg_attribute rx on rx.attrelid = k.confrelid and rx.attnum = k.confkey[1]
  where k.contype = 'f' and cardinality(k.conkey) = 1
) found order by kind, a, pos`

const MYSQL = `select kind, a, b, c, d from (
  select 'column' kind, concat(table_schema, '.', table_name) a, column_name b, '' c, '' d, ordinal_position pos
  from information_schema.columns
  where table_schema not in ('mysql', 'sys', 'performance_schema', 'information_schema')
  union all
  select 'ref', concat(k.table_schema, '.', k.table_name), k.column_name, concat(k.referenced_table_schema, '.', k.referenced_table_name), k.referenced_column_name, 0
  from information_schema.key_column_usage k
  where k.referenced_table_name is not null and not exists (
    select 1 from information_schema.key_column_usage o
    where o.constraint_schema = k.constraint_schema and o.constraint_name = k.constraint_name and o.table_name = k.table_name and o.ordinal_position > 1)
) found order by kind, a, pos`

export function readCatalog(rows: DBResultSet['rows']): Catalog {
  const catalog: Catalog = { columns: new Map(), choices: new Map(), refs: new Map() }
  const push = (to: Map<string, string[]>, key: string, value: string) => {
    const list = to.get(key)
    if (list) list.push(value)
    else to.set(key, [value])
  }
  for (const [kind, a, b, c, d] of rows) {
    if (a === null || b === null) continue
    if (kind === 'column') push(catalog.columns, a, b)
    else if (kind === 'choice') push(catalog.choices, a, b)
    else if (kind === 'ref' && c && d) catalog.refs.set(`${a}.${b}`, { table: c, column: d })
  }
  return catalog
}

/** Undefined until it is read, and for engines without one; nothing waits for it. */
export function useCatalog(serviceId: string, envId: string, engine: string | undefined): Catalog | undefined {
  const sql = engine === 'postgres' ? POSTGRES : engine === 'mysql' ? MYSQL : undefined
  const catalog = useQuery({
    queryKey: keys.dbCatalog(serviceId, envId),
    queryFn: async () => readCatalog(((await api.dbQuery(serviceId, envId, { query: sql! })) as DBResultSet).rows),
    enabled: !!sql,
    staleTime: 60_000,
    retry: false,
  })
  return catalog.data
}

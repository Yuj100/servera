import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, Copy, Download, History, Maximize2 } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Code } from '@/components/code/Code'
import { Button } from '@/components/ui/Button'
import { DoneButton, DrawnCheck } from '@/components/ui/DoneButton'
import { EmptyState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Switch } from '@/components/ui/Input'
import { MenuChoice, MenuChoices, MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { searchRow } from '@/components/ui/SearchField'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { copyText } from '@/lib/clipboard'
import { latency, pluralize } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { useFlash } from '@/lib/motion'
import { overlayOpen } from '@/lib/platform'
import { keys, useCreateBackup } from '@/lib/queries'
import type { Lang } from '@/lib/syntax'
import type { DatabaseEngine, DBResultSet, DBTable, MongoDocument } from '@/lib/types'
import type { Catalog } from './catalog'
import { kindOfValues, naturalWidth } from './columns'
import { CUT, cutIn } from './copy'
import { Over } from './DataFrame'
import { DataGrid } from './DataGrid'
import { DocumentPage } from './DocumentPage'
import { DocumentGrid, DocumentItems, DocumentTree } from './DocumentViews'
import type { EditorHandle, Mark } from './Editor'
import { listKeys } from './listKeys'
import { parseJSON, queryHistory, remember, statusWords } from './format'
import { spanOf, type GridHandle, type GridRow, type Spot } from './grid'
import { JsonTree } from './JsonTree'
import { plainValue } from './mongoDocs'
import { readProblem, type Problem } from './problem'
import { replyTable } from './redisKeys'
import { RowPage } from './RowPage'
import { saveFile } from './saveFile'
import { cutOf, toCSV, toJSON, toSheet } from './rowView'
import { isObject } from './shell'
import { ShapeButton } from './ShapeButton'
import { suggestMongo, suggestRedis, suggestSQL } from './suggest'
import { useShape } from './useShape'

const Editor = lazy(() => import('./Editor'))

const HINT: Record<DatabaseEngine, string> = {
  postgres: 'select * from users limit 100',
  mysql: 'select * from users limit 100',
  mongo: 'db.users.find({ active: true })',
  redis: 'HGETALL user:1',
}

/** From this many on, a field to find a query in. */
const MANY = 12

type Answer = Awaited<ReturnType<typeof api.dbQuery>>
interface Shown {
  answer: Answer
  asked: string
  took: number
  /** Which run it came from: another one starts at the top again. */
  run: number
}

/**
 * Query: a statement, a mongosh expression or a Redis command, and what it answers. The database
 * itself refuses a change until Allow writes is on; then the editor is outlined in blue.
 */
export function QueryView({
  of,
  engine,
  canEdit,
  catalog,
  start,
  ask,
}: {
  of: { serviceId: string; envId: string }
  engine: DatabaseEngine
  canEdit: boolean
  catalog: Catalog | undefined
  /** What the editor begins with when nothing was asked here before. */
  start?: string
  /** A text another view brings along, and whether to ask it at once; each object is written once. */
  ask?: { text: string; run?: boolean }
}) {
  const { serviceId, envId } = of
  const qc = useQueryClient()
  const historyKey = `servera.query.${serviceId}.${envId}`
  const [history, setHistory] = useState(() => queryHistory(historyKey))
  const [text, setText] = useKept(`query:${serviceId}:${envId}`, history[0] ?? start ?? '')
  const [part, setPart] = useState<{ from: number; to: number }>()
  const [write, setWrite] = useState(false)
  const [shown, setShown] = useState<Shown>()
  const [problem, setProblem] = useState<Problem & { mark?: Mark }>()
  const [shape, setShape] = useShape(serviceId)
  const editor = useRef<EditorHandle>(null)
  const written = useRef<object>(undefined)
  const { database, databases, setDatabase, collections } = useMongoDatabase(of, engine)

  const run = useMutation({
    // What went wrong is said at its place in the text.
    meta: { silent: true },
    mutationFn: async (asked: { query: string; from: number; write: boolean }) => {
      const began = performance.now()
      const answer = await api.dbQuery(serviceId, envId, { query: asked.query, write: asked.write, database })
      return { answer, took: performance.now() - began }
    },
    onSuccess: (done, asked) => {
      setProblem(undefined)
      setShown((s) => ({ ...done, asked: asked.query, run: (s?.run ?? 0) + 1 }))
      remember(historyKey, asked.query)
      setHistory(queryHistory(historyKey))
      if (asked.write) void qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) })
    },
    onError: (e, asked) => {
      const p = readProblem(errorMessage(e), asked.query)
      setShown(undefined)
      setProblem({ ...p, mark: p.at && !p.writes ? { from: p.at.from + asked.from, to: p.at.to + asked.from, text: p.text, more: p.more } : undefined })
    },
  })
  const { mutate, isPending } = run
  useEffect(() => {
    if (!ask || written.current === ask) return
    written.current = ask
    editor.current?.write(ask.text)
    setText(ask.text)
    if (ask.run) mutate({ query: ask.text, from: 0, write: false })
  }, [ask, setText, mutate])
  const submit = useCallback(() => {
    const from = part?.from ?? 0
    const chosen = part ? text.slice(part.from, part.to) : text
    if (isPending || !chosen.trim()) return
    // The server reads it without the space around it: places are counted from its first letter.
    mutate({ query: chosen.trim(), from: from + chosen.length - chosen.trimStart().length, write })
  }, [isPending, mutate, part, text, write])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Enter' || !(e.metaKey || e.ctrlKey) || e.defaultPrevented || overlayOpen()) return
      e.preventDefault()
      submit()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [submit])

  const suggest = (t: string, pos: number) =>
    engine === 'mongo' ? suggestMongo(t, pos, collections, database ?? '') : engine === 'redis' ? suggestRedis(t, pos) : suggestSQL(t, pos, catalog, engine)
  const answer = shown?.answer
  const set = useMemo(() => (!answer ? undefined : 'columns' in answer ? answer : 'reply' in answer ? replyTable(answer.reply) : undefined), [answer])
  // How a statement would run is a text of many lines, not rows.
  const plan = set?.columns.length === 1 && /^(QUERY PLAN|EXPLAIN)$/.test(set.columns[0]) ? set.rows.map((r) => r[0]).join('\n') : undefined
  // What a statement without rows to show did: "3 rows changed".
  const did = set?.columns.length === 0 ? statusWords(set.status, shown?.asked) : undefined
  const documents = answer && 'result' in answer ? documentsIn(answer.result) : undefined

  return (
    <div className="flex h-full flex-col">
      <div className={cn('pane mx-5 shrink-0 transition-shadow duration-surface [--editor-pad:28px] max-md:mx-3 max-md:[--editor-pad:16px]', write && 'shadow-[inset_0_0_0_1.5px_var(--change)]')}>
        <div className={cn('[&_.cm-scroller]:max-h-[42vh]', engine === 'redis' ? '[&_.cm-content]:min-h-[54px]!' : '[&_.cm-content]:min-h-[124px]!')}>
          <Suspense fallback={<div className={engine === 'redis' ? 'h-[54px]' : 'h-[124px]'} />}>
            <Editor
              ref={editor}
              label="Query"
              language={engine}
              start={text}
              hint={HINT[engine]}
              mark={problem?.mark}
              suggest={suggest}
              onChange={(t) => {
                setText(t)
                setProblem(undefined)
              }}
              onSelect={setPart}
              onRun={submit}
            />
          </Suspense>
        </div>
        <div className="flex min-h-15 flex-wrap items-center gap-x-1 gap-y-2 py-3 pr-3 pl-7 max-md:pl-4">
          {canEdit && (
            <label className="mr-2 flex h-9 items-center gap-2.5 text-caption font-medium">
              <Switch
                checked={write}
                onChange={(on) => {
                  setWrite(on)
                  if (problem?.writes) setProblem(undefined)
                }}
                label="Allow writes"
              />
              Allow writes
            </label>
          )}
          {databases.length > 1 && (
            <MenuRoot>
              <MenuTrigger asChild>
                <Button variant="ghost" aria-label={`Database: ${database}`}>
                  <span className="max-w-40 truncate">{database}</span>
                  <ChevronDown className="size-4 text-fg-subtle" aria-hidden />
                </Button>
              </MenuTrigger>
              <MenuContent align="start">
                <MenuChoices value={database ?? ''} onChange={setDatabase}>
                  {databases.map((d) => (
                    <MenuChoice key={d} value={d}>
                      {d}
                    </MenuChoice>
                  ))}
                </MenuChoices>
              </MenuContent>
            </MenuRoot>
          )}
          {write && <BackUpFirst serviceId={serviceId} envId={envId} />}
          {/* What came back; on a phone in a line of its own. */}
          <span className="flex min-w-0 flex-1 items-center justify-end gap-1 max-md:order-1 max-md:basis-full max-md:justify-between max-md:empty:hidden">
            {shown && !isPending && (
              <span role="status" className="truncate px-2 text-caption text-fg-muted tabular-nums animate-fade-in max-md:px-0">
                {did && <DrawnCheck key={shown.run} className="mr-1.5 inline-block align-[-2px] text-success" />}
                {[did, set && set.columns.length > 0 && plan === undefined && `${set.truncated ? 'first ' : ''}${pluralize(set.rows.length, 'row')}`, documents && `${answer && 'more' in answer && answer.more ? 'first ' : ''}${pluralize(documents.length, 'document')}`, latency(shown.took)].filter(Boolean).join(' · ')}
              </span>
            )}
            {documents && <ShapeButton shape={shape} onShape={setShape} />}
            {set && set.rows.length > 0 && plan === undefined && (
              <IconButton
                label="Download as CSV"
                onClick={() => {
                  saveFile(new Blob([toCSV(set.columns, set.rows)], { type: 'text/csv' }), 'result.csv')
                  if (set.cut.length > 0) toast(`File downloaded: ${CUT}`)
                }}
              >
                <Download className="size-[18px]" />
              </IconButton>
            )}
          </span>
          <span className="ml-auto flex items-center gap-1">
            {history.length > 0 && (
              <Before
                history={history}
                lang={engine === 'mongo' ? 'mongo' : engine === 'redis' ? 'shell' : 'sql'}
                onChoose={(q) => {
                  editor.current?.write(q)
                  setText(q)
                }}
              />
            )}
            <Button variant="primary" className="ml-1.5" loading={isPending} disabled={!text.trim()} onClick={submit}>
              {part ? 'Run Selection' : 'Run'}
            </Button>
          </span>
        </div>
      </div>
      {problem && !problem.mark && (
        <p className="px-12 pt-4 text-caption break-words whitespace-pre-line animate-fade-in max-md:px-7">
          <span className="text-danger">{problem.text}</span>
          {(problem.more ?? problem.writes) && (
            <span className="block text-fg-muted">{problem.more ?? (canEdit ? 'Turn on Allow writes to run it.' : 'Only an admin of the project can change data.')}</span>
          )}
        </p>
      )}
      {shown && (
        <div className={cn('mt-2 min-h-0 flex-1 transition-opacity', isPending && 'opacity-50')}>
          {set ? (
            plan !== undefined ? (
              <Reply value={plan} />
            ) : (
              set.columns.length > 0 && <Rows key={shown.run} set={set} />
            )
          ) : documents ? (
            <Found key={shown.run} docs={documents} shape={shape} />
          ) : (
            <Reply value={'result' in shown.answer ? shown.answer.result : 'reply' in shown.answer ? (shown.answer.text ?? shown.answer.reply) : null} />
          )}
        </div>
      )}
    </div>
  )
}

/** The documents an answer is a list of. */
function documentsIn(result: unknown): MongoDocument[] | undefined {
  return Array.isArray(result) && result.length > 0 && result.every((d) => isObject(d)) ? result : undefined
}

/** The MongoDB database a query runs on: the one chosen here, else the one that was browsed last. */
function useMongoDatabase({ serviceId, envId }: { serviceId: string; envId: string }, engine: DatabaseEngine) {
  const key = `servera.query-db.${serviceId}.${envId}`
  const [chosen, setChosen] = useState(() => localStorage.getItem(key))
  const mongo = engine === 'mongo'
  const databases = useQuery({ queryKey: keys.dbDatabases(serviceId, envId), queryFn: () => api.dbDatabases(serviceId, envId), enabled: mongo })
  const tables = useQuery({ queryKey: keys.dbTables(serviceId, envId), queryFn: () => api.dbTables(serviceId, envId), enabled: mongo })
  const names = databases.data ?? []
  const browsed = sessionStorage.getItem(`servera.db-open.${serviceId}`)?.split('.')[0]
  return {
    databases: names,
    database: mongo ? ([chosen, browsed].find((d) => d && names.includes(d)) ?? names[0] ?? 'test') : undefined,
    collections: tables.data as DBTable[] | undefined,
    setDatabase: (d: string) => {
      localStorage.setItem(key, d)
      setChosen(d)
    },
  }
}

function BackUpFirst({ serviceId, envId }: { serviceId: string; envId: string }) {
  const backup = useCreateBackup(serviceId, envId)
  const [started, flash] = useFlash()
  return (
    <DoneButton variant="ghost" done={started} doneLabel="Backup Started" loading={backup.isPending} onClick={() => backup.mutate('logical', { onSuccess: flash })}>
      Back Up First
    </DoneButton>
  )
}

/** What was asked here before, the latest first. */
function Before({ history, lang, onChoose }: { history: string[]; lang: Lang; onChoose: (query: string) => void }) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const wanted = text.trim().toLowerCase()
  return (
    <PopoverRoot
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (o) setText('')
      }}
    >
      <PopoverTrigger asChild>
        <IconButton label="History">
          <History className="size-[18px]" />
        </IconButton>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-[460px] flex-col" onKeyDown={(e) => listKeys(e, '[data-query]')}>
        {history.length > MANY && (
          <input aria-label="Search queries" placeholder="Search" spellCheck={false} autoComplete="off" value={text} onChange={(e) => setText(e.target.value)} className={searchRow} />
        )}
        <div className="max-h-[420px] min-h-0 overflow-y-auto overscroll-contain p-1.5">
          {history
            .filter((q) => q.toLowerCase().includes(wanted))
            .map((q) => (
              <button
                key={q}
                type="button"
                data-query
                title={q}
                onClick={() => {
                  setOpen(false)
                  onChoose(q)
                }}
                className="block w-full truncate rounded-control px-3 py-2 text-left font-mono text-caption transition-colors hover:bg-surface-3 focus-visible:bg-surface-3 focus-visible:outline-none"
              >
                <Code lang={lang}>{q.replace(/\s+/g, ' ')}</Code>
              </button>
            ))}
        </div>
      </PopoverContent>
    </PopoverRoot>
  )
}

/** The rows a statement answered with, in the grid the tables have. */
function Rows({ set }: { set: DBResultSet }) {
  const grid = useRef<GridHandle>(null)
  const [reading, setReading] = useState<number | null>(null)
  const { columns, natural, rows } = useMemo(() => {
    const looks = set.columns.map((name, i) => {
      const kind = kindOfValues(set.rows.map((r) => r[i]))
      return { name, kind, end: kind === 'number' }
    })
    return {
      columns: looks,
      natural: looks.map((c, i) => naturalWidth(c.name, undefined, c.kind === 'binary' ? ['0'.repeat(22)] : set.rows.slice(0, 500).map((r) => r[i]))),
      rows: set.rows.map((cells, i): GridRow => ({ id: String(i), cells, cut: cutOf(set, i) })),
    }
  }, [set])
  const row = reading === null ? undefined : rows[reading]
  const copy = (spot: Spot) => {
    if (spot.to !== undefined) {
      const [from, to] = spanOf(spot)
      const some = rows.slice(from, to + 1)
      return void copyText(toSheet(set.columns, some.map((r) => r.cells)), pluralize(some.length, 'row'), cutIn(some.some((r) => r.cut)))
    }
    const v = rows[spot.row]?.cells[spot.col]
    if (v != null) void copyText(v, 'Value', cutIn(rows[spot.row].cut?.has(spot.col)))
  }
  const asJSON = (r: GridRow | undefined) => r && void copyText(toJSON(columns, r.cells), 'Row', cutIn(!!r.cut))
  return (
    <>
      <DataGrid
        ref={grid}
        label="Result"
        columns={columns}
        natural={natural}
        count={rows.length}
        rowAt={(i) => rows[i]}
        onOpen={setReading}
        onCopy={copy}
        empty={<EmptyState title="No rows" />}
        menu={(spot) => (
          <>
            <MenuItem icon={<Copy />} onSelect={() => copy(spot)}>
              {spot.to === undefined ? 'Copy Value' : `Copy ${pluralize(spanOf(spot)[1] - spanOf(spot)[0] + 1, 'Row')}`}
            </MenuItem>
            {spot.to === undefined && (
              <>
                <MenuItem icon={<Copy />} onSelect={() => asJSON(rows[spot.row])}>
                  Copy as JSON
                </MenuItem>
                <MenuItem icon={<Maximize2 />} onSelect={() => setReading(spot.row)}>
                  Open Row
                </MenuItem>
              </>
            )}
          </>
        )}
      />
      {reading !== null && (
        <Over>
          <RowPage
            title={`Row ${reading + 1}`}
            columns={columns}
            row={row}
            onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < rows.length - 1 ? () => setReading(reading + 1) : undefined }}
            menu={
              <MenuItem icon={<Copy />} onSelect={() => asJSON(row)}>
                Copy as JSON
              </MenuItem>
            }
            onClose={() => {
              setReading(null)
              grid.current?.select({ row: reading, col: 0 })
            }}
          />
        </Over>
      )}
    </>
  )
}

/** The documents an expression answered with. */
function Found({ docs, shape }: { docs: MongoDocument[]; shape: 'tree' | 'table' }) {
  const [reading, setReading] = useState<number | null>(null)
  const doc = reading === null ? undefined : docs[reading]
  const items = (d: MongoDocument, _: number, inTree?: React.ReactNode) => <DocumentItems doc={d}>{inTree}</DocumentItems>
  return (
    <>
      {shape === 'tree' ? <DocumentTree docs={docs} onOpen={setReading} items={items} /> : <DocumentGrid name="Result" docs={docs} onOpen={setReading} items={items} />}
      {doc && reading !== null && (
        <Over>
          <DocumentPage
            title={doc._id === undefined ? `Document ${reading + 1}` : plainValue(doc._id)}
            doc={doc}
            onStep={{ previous: reading > 0 ? () => setReading(reading - 1) : undefined, next: reading < docs.length - 1 ? () => setReading(reading + 1) : undefined }}
            menu={items(doc, reading)}
            onClose={() => setReading(null)}
          />
        </Over>
      )}
    </>
  )
}

/** An answer that is one value: a number, a text, or something with a shape of its own. */
function Reply({ value }: { value: unknown }) {
  const shaped = typeof value === 'string' ? parseJSON(value) : value
  return (
    <div className="h-full overflow-auto px-12 pt-3 pb-(--foot) max-md:px-7">
      {shaped === undefined ? (
        <pre className="font-mono text-caption leading-relaxed break-words whitespace-pre-wrap"><Code lang="value">{String(value)}</Code></pre>
      ) : (
        <JsonTree value={shaped} />
      )}
    </div>
  )
}

import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { ArrowDownUp, X } from 'lucide-react'
import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { CodeArea } from '@/components/code/CodeField'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { count } from '@/lib/format'
import { useKept } from '@/lib/kept'
import { keys } from '@/lib/queries'
import type { DBTable, MongoDocument, MongoPage } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { Token } from './ColumnMenu'
import { BackLine, Over, overLine, Reload, Split, TopLine } from './DataFrame'
import { DocumentPage } from './DocumentPage'
import { DocumentGrid, DocumentItems, DocumentTree } from './DocumentViews'
import type { GridHandle } from './grid'
import { LoadingLines, LoadingRows } from './Loading'
import { docId, plainValue, readFilter, readOrder, readSort, tooLarge } from './mongoDocs'
import { NameList } from './NameList'
import { firstTable, tableId, useNarrow, type DataPlace } from './place'
import { readProblem, refusal } from './problem'
import { Refused } from './Refused'
import { ShapeButton } from './ShapeButton'
import { shellText } from './shell'
import { useShape } from './useShape'

const PAGE = 30
const NONE: MongoDocument[] = []

/** A page of them, and how many of it were deleted here since it was read. */
type Page = MongoPage & { gone?: number }

interface Of {
  projectId: string
  serviceId: string
  envId: string
}

/** Browse, for MongoDB: the collections, and the documents of the one that is open, as a tree or as a table. */
export function MongoBrowse({ of, place, canEdit, onQuery }: { of: Of; place: DataPlace; canEdit: boolean; /** Goes to Query with this in the editor. */ onQuery: (text: string) => void }) {
  const { serviceId, envId } = of
  const narrow = useNarrow()
  const tables = useQuery({ queryKey: keys.dbTables(serviceId, envId), queryFn: () => api.dbTables(serviceId, envId) })
  const failure = useFailure(tables)
  const named = (id: string | undefined) => tables.data?.find((t) => tableId(t) === id)
  const open = named(place.open) ?? (narrow ? undefined : (named(place.last) ?? firstTable(tables.data)))

  if (failure) return <PageError page className={overLine} error={failure} message={refusal(failure)} onRetry={() => tables.refetch()} />
  if (tables.data?.length === 0) {
    return (
      <EmptyState
        className="h-full"
        title="No collections yet"
        action={
          canEdit && (
            <Button size="lg" variant="primary" onClick={() => onQuery('db.createCollection("notes")')}>
              Create Collection
            </Button>
          )
        }
      />
    )
  }
  return (
    <Split list={<NameList label="Collections" find="Search collections" projectId={of.projectId} tables={tables.data} open={open && tableId(open)} />}>
      {open && <Documents key={tableId(open)} of={of} table={open} place={place} canEdit={canEdit && open.kind === 'table'} narrow={narrow} />}
    </Split>
  )
}

/** What is open over the list: a document by its place, or a new one that begins with this text. */
type Opened = { index: number; edit?: boolean } | { start: string }

function Documents({ of, table, place, canEdit, narrow }: { of: Of; table: DBTable; place: DataPlace; canEdit: boolean; narrow: boolean }) {
  const { serviceId, envId } = of
  const id = tableId(table)
  const qc = useQueryClient()
  const grid = useRef<GridHandle>(null)
  const [filter, setFilter] = useKept(`filter:${serviceId}:${envId}:${id}`, '')
  const [sort, setSort] = useKept(`order:${serviceId}:${envId}:${id}`, '')
  const [shape, setShape] = useShape(serviceId)
  const [opened, setOpened] = useState<Opened>()
  const [deleting, setDeleting] = useState<MongoDocument>()

  const found = useInfiniteQuery({
    queryKey: keys.dbDocuments(serviceId, envId, id, filter, sort),
    queryFn: ({ pageParam }): Promise<Page> => api.dbDocuments(serviceId, envId, { table: id, filter: filter || undefined, sort: sort || undefined, skip: pageParam, limit: PAGE }),
    initialPageParam: 0,
    // What was deleted here since is in neither the page nor the database.
    getNextPageParam: (last, pages) => (last.documents.length + (last.gone ?? 0) < PAGE ? undefined : pages.reduce((n, p) => n + p.documents.length, 0)),
    // The same filter is refused the same way.
    retry: false,
  })
  // While another filter is asked, and when it is refused, the documents from before stay.
  const [last, setLast] = useState<InfiniteData<Page>>()
  if (found.data && found.data !== last) setLast(found.data)
  const data = found.data ?? last
  const docs = useMemo(() => data?.pages.flatMap((p) => p.documents) ?? NONE, [data])
  const newest = data?.pages.at(-1)
  const { hasNextPage, isFetching, fetchNextPage } = found
  const more = useCallback(() => {
    if (hasNextPage && !isFetching) void fetchNextPage()
  }, [fetchNextPage, hasNextPage, isFetching])
  const reload = () => void qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) })

  /** Shows a write at once, where the document stands, without reading everything again. */
  const putBack = (which: string, doc: MongoDocument | undefined) =>
    qc.setQueriesData<InfiniteData<Page>>({ queryKey: keys.dbDocuments(serviceId, envId, id, filter, sort) }, (d) =>
      d && {
        ...d,
        pages: d.pages.map((p) => ({
          ...p,
          total: doc || p.total < 0 ? p.total : p.total - 1,
          gone: (p.gone ?? 0) + (!doc && p.documents.some((x) => docId(x) === which) ? 1 : 0),
          documents: p.documents.flatMap((x) => (docId(x) !== which ? [x] : doc ? [doc] : [])),
        })),
      },
    )
  const remove = useMutation({
    meta: { silent: true },
    mutationFn: (doc: MongoDocument) => api.dbWriteDocument(serviceId, envId, { table: id, op: 'delete', id: docId(doc) }),
    onSuccess: (_, doc) => {
      // In the list it is seen to go; an open one closes.
      if (opened) toast.success('Document deleted')
      setDeleting(undefined)
      setOpened(undefined)
      putBack(docId(doc), undefined)
    },
  })
  const replace = async (doc: MongoDocument, json: string) => {
    await api.dbWriteDocument(serviceId, envId, { table: id, op: 'replace', id: docId(doc), document: json })
    const next = JSON.parse(json) as MongoDocument
    qc.setQueryData(keys.dbRow(serviceId, envId, id, { _id: docId(doc) }), { _id: doc._id, ...next })
    if (tooLarge(doc) === undefined) putBack(docId(doc), { _id: doc._id, ...next })
    else reload()
  }
  const add = async (json: string) => {
    await api.dbWriteDocument(serviceId, envId, { table: id, op: 'insert', document: json })
    reload()
    toast.success('Document added')
  }
  const duplicate = (doc: MongoDocument) => setOpened({ start: shellText(Object.fromEntries(Object.entries(doc).filter(([k]) => k !== '_id'))) })

  /** In the tree a document is read where it stands: there it opens and closes instead. */
  const items = (doc: MongoDocument, index: number, inTree?: ReactNode) => (
    <DocumentItems
      doc={doc}
      onOpen={opened || inTree !== undefined ? undefined : () => setOpened({ index })}
      onEdit={canEdit && !opened && tooLarge(doc) === undefined ? () => setOpened({ index, edit: true }) : undefined}
      onDuplicate={canEdit && tooLarge(doc) === undefined ? () => duplicate(doc) : undefined}
      onDelete={canEdit ? () => setDeleting(doc) : undefined}
    >
      {inTree}
    </DocumentItems>
  )

  const words = newest && newest.total >= 0 && `${newest.exact ? '' : 'about '}${count(newest.total)} ${newest.total === 1 ? 'document' : 'documents'}`
  const refused = found.isError && data ? readProblem(errorMessage(found.error)) : undefined
  const look = (
    <>
      <FilterField applied={filter} onApply={setFilter} />
      <Order sort={sort} onSort={setSort} />
    </>
  )
  const dim = !found.data && !!data
  const at = opened && 'index' in opened ? opened.index : undefined

  return (
    <div className="flex h-full flex-col">
      <TopLine>
        {narrow ? <BackLine name={table.name} onBack={() => place.go({ view: 'browse' })} /> : look}
        <span className="min-w-0 flex-1" />
        {words && !dim && <span className="shrink-0 px-2 text-caption text-fg-muted tabular-nums animate-fade-in max-lg:hidden">{words}</span>}
        <ShapeButton shape={shape} onShape={setShape} />
        {!narrow && <Reload busy={isFetching} onReload={reload} />}
        {canEdit && (
          <Button className="ml-1" onClick={() => setOpened({ start: '{\n  \n}' })}>
            Add Document
          </Button>
        )}
      </TopLine>
      {narrow && <div className="flex shrink-0 items-center gap-1 px-5 pb-2.5">{look}</div>}
      {refused && <p className="shrink-0 px-12 pb-3 text-caption break-words text-danger max-md:px-5">{refused.text}</p>}
      <div className={cn('min-h-0 flex-1 transition-opacity', dim && 'opacity-50')}>
        {!data ? (
          found.isError ? (
            <PageError className="h-full" title={`${table.name} could not be read`} error={found.error} message={refusal(found.error)} onRetry={reload} />
          ) : shape === 'tree' ? (
            <div className="px-12 pt-1 max-md:px-5">
              <LoadingLines lines={12} />
            </div>
          ) : (
            <LoadingRows />
          )
        ) : docs.length === 0 ? (
          filter ? (
            <EmptyState className="h-full" title="No document matches" action={<Button onClick={() => setFilter('')}>Clear Filter</Button>} />
          ) : (
            <EmptyState className="h-full" title="No documents yet" />
          )
        ) : shape === 'tree' ? (
          <DocumentTree key={`${filter} ${sort}`} docs={docs} more={hasNextPage} onMore={more} onOpen={(index) => setOpened({ index })} items={items} />
        ) : (
          <DocumentGrid
            ref={grid}
            name={table.name}
            widthsKey={`servera.db-widths.${serviceId}.${id}`}
            docs={docs}
            more={hasNextPage}
            onMore={more}
            asked={{ filter, sort, onFilter: setFilter, onSort: setSort }}
            onOpen={(index) => setOpened({ index })}
            items={items}
          />
        )}
      </div>
      {opened && (
        <Over>
          {'start' in opened ? (
            <DocumentPage key={opened.start} title="New Document" start={opened.start} onSave={add} onClose={() => setOpened(undefined)} />
          ) : (
            docs[opened.index] && (
              <OpenDocument
                of={of}
                table={table}
                doc={docs[opened.index]}
                edit={opened.edit}
                onSave={canEdit ? (json) => replace(docs[opened.index], json) : undefined}
                onStep={{ previous: at! > 0 ? () => setOpened({ index: at! - 1 }) : undefined, next: at! < docs.length - 1 ? () => setOpened({ index: at! + 1 }) : undefined }}
                menu={items(docs[opened.index], opened.index)}
                onClose={() => {
                  setOpened(undefined)
                  grid.current?.select({ row: opened.index, col: 0 })
                }}
              />
            )
          )}
        </Over>
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={() => {
          setDeleting(undefined)
          remove.reset()
        }}
        title="Delete This Document?"
        description="Only a backup brings it back."
        confirmLabel="Delete"
        danger
        loading={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
      >
        {remove.isError && <Refused error={remove.error} />}
      </ConfirmDialog>
    </div>
  )
}

/** A document that is open, with the ones over the limit read whole first. */
function OpenDocument({ of, table, doc, edit, onSave, onStep, menu, onClose }: { of: Of; table: DBTable; doc: MongoDocument; edit?: boolean; onSave?: (json: string) => Promise<unknown>; onStep: { previous?: () => void; next?: () => void }; menu: ReactNode; onClose: () => void }) {
  const id = tableId(table)
  const large = tooLarge(doc) !== undefined
  const whole = useQuery({
    queryKey: keys.dbRow(of.serviceId, of.envId, id, { _id: docId(doc) }),
    queryFn: () => api.dbDocument(of.serviceId, of.envId, id, docId(doc)),
    enabled: large,
  })
  return (
    <DocumentPage
      title={
        <>
          <span className="font-normal text-fg-muted">{table.name}</span> {plainValue(doc._id)}
        </>
      }
      doc={large ? whole.data : doc}
      failed={large && whole.isError ? { error: whole.error, onRetry: () => void whole.refetch() } : undefined}
      edit={edit}
      onSave={onSave}
      onStep={onStep}
      menu={menu}
      onClose={onClose}
    />
  )
}

/** What to look for, in the words of a query. Return asks. */
function FilterField({ applied, onApply }: { applied: string; onApply: (filter: string) => void }) {
  const field = useRef<HTMLTextAreaElement>(null)
  const [text, setText] = useState(applied)
  const [was, setWas] = useState(applied)
  if (was !== applied) {
    // A column's menu wrote another one.
    setWas(applied)
    setText(applied)
  }
  const wanted = readFilter(text)
  const button = 'absolute top-1 right-1 flex h-7 items-center justify-center rounded-full transition-colors'
  return (
    <form
      className="relative min-w-0 flex-1 basis-xl md:max-w-xl"
      onSubmit={(e) => {
        e.preventDefault()
        setText(wanted)
        onApply(wanted)
      }}
    >
      <div
        className={cn(
          'h-9 rounded-control bg-[var(--field)] focus-within:bg-bg focus-within:shadow-[inset_0_0_0_1.5px_var(--fg)]',
          wanted !== applied ? 'pr-16' : 'pr-9',
        )}
      >
        <CodeArea
          ref={field}
          line
          lang="mongo"
          aria-label="Filter"
          placeholder='{ status: "active" }'
          enterKeyHint="search"
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
              e.preventDefault()
              e.currentTarget.form?.requestSubmit()
            }
            if (e.key !== 'Escape' || text === applied) return
            e.stopPropagation()
            setText(applied)
          }}
          className="py-2 pr-1 pl-3.5 text-caption"
        />
      </div>
      {wanted !== applied ? (
        <button type="submit" className={cn(button, 'bg-surface-3 px-3 text-caption font-medium')}>
          Find
        </button>
      ) : (
        applied && (
          <button
            type="button"
            aria-label="Clear Filter"
            onClick={() => {
              onApply('')
              field.current?.focus()
            }}
            className={cn(button, 'w-7 text-fg-muted hover:text-fg')}
          >
            <X className="size-3.5" />
          </button>
        )
      )}
    </form>
  )
}

/** The order of the documents: by one field in words, by several as they are written. */
function Order({ sort, onSort }: { sort: string; onSort: (sort: string) => void }) {
  const [open, setOpen] = useState(false)
  const one = readSort(sort)
  if (sort) {
    return (
      <Token
        what="order"
        name={one ? one.column : 'Order'}
        condition={one ? (one.desc ? 'descending' : 'ascending') : sort}
        onRemove={() => onSort('')}
        form={(close) => (
          <OrderForm
            sort={sort}
            onSort={(s) => {
              close()
              onSort(s)
            }}
          />
        )}
      />
    )
  }
  return (
    <PopoverRoot open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <IconButton label="Sort">
          <ArrowDownUp className="size-4" />
        </IconButton>
      </PopoverTrigger>
      <PopoverContent className="w-64">
        <OrderForm
          sort=""
          onSort={(s) => {
            setOpen(false)
            onSort(s)
          }}
        />
      </PopoverContent>
    </PopoverRoot>
  )
}

function OrderForm({ sort, onSort }: { sort: string; onSort: (sort: string) => void }) {
  // Newest first is what is asked most.
  const [text, setText] = useState(sort || '{ _id: -1 }')
  return (
    <form
      className="flex flex-col gap-2 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        onSort(readOrder(text))
      }}
    >
      <Input aria-label="Sort by" className="font-mono" autoCapitalize="off" autoComplete="off" spellCheck={false} value={text} onFocus={(e) => e.target.select()} onChange={(e) => setText(e.target.value)} />
      <Button type="submit">Sort</Button>
    </form>
  )
}

// What a browser gives when something is dropped or chosen. Reading it is lib/pack.ts, which a page
// loads once there is a folder.

/** A file or a folder as a browser gives it. */
export interface Entry {
  name: string
  /** A file's content; a folder has `list`. */
  file?: () => Promise<Blob>
  list?: () => Promise<Entry[]>
}

/** Why a folder was not read or packed, in a sentence for the person who dropped it. */
export class PackError extends Error {}

/** What was dropped: a folder, or the files themselves, which count as one without a name. */
export interface Dropped {
  /** One file and no folder: an archive or a Compose file is not packed again. */
  file?: File
  folder?: Entry
}

/** Reads a drop. It must be called while the event is handled: afterwards the browser has forgotten it. */
export function dropped(data: DataTransfer): Dropped | undefined {
  const entries = Array.from(data.items, (i) => (i.kind === 'file' ? i.webkitGetAsEntry() : null)).filter((e) => e !== null)
  if (entries.length === 0) return data.files.length ? given(data.files) : undefined
  if (entries.length > 1) return { folder: { name: '', list: () => Promise.resolve(entries.map(entry)) } }
  if (entries[0].isDirectory) return { folder: entry(entries[0]) }
  return { file: data.files[0], folder: { name: '', list: () => Promise.resolve([entry(entries[0])]) } }
}

function entry(e: FileSystemEntry): Entry {
  if (e.isFile) return { name: e.name, file: () => new Promise((ok, no) => (e as FileSystemFileEntry).file(ok, () => no(new PackError(`${e.name} could not be read.`)))) }
  return {
    name: e.name,
    list: async () => {
      const reader = (e as FileSystemDirectoryEntry).createReader()
      const all: Entry[] = []
      // A browser gives a folder in pieces of a hundred.
      for (;;) {
        const some = await new Promise<FileSystemEntry[]>((ok, no) => reader.readEntries(ok, () => no(new PackError(`${e.name} could not be read.`))))
        if (some.length === 0) return all
        all.push(...some.map(entry))
      }
    },
  }
}

/** What was chosen with <input type="file">, with or without `webkitdirectory`. */
export function given(files: FileList | File[]): Dropped | undefined {
  const all = Array.from(files)
  if (all.length === 0) return undefined
  const root: Tree = new Map()
  for (const f of all) {
    const parts = (f.webkitRelativePath || f.name).split('/')
    let at = root
    for (const p of parts.slice(0, -1)) {
      const next = at.get(p)
      if (next instanceof Map) at = next
      else at.set(p, (at = new Map()))
    }
    at.set(parts[parts.length - 1], f)
  }
  const [only] = root
  if (root.size === 1 && only[1] instanceof Map) return { folder: branch(only[0], only[1]) }
  return { file: all.length === 1 ? all[0] : undefined, folder: branch('', root) }
}

type Tree = Map<string, File | Tree>

const branch = (name: string, tree: Tree): Entry => ({
  name,
  list: () => Promise.resolve([...tree].map(([n, v]) => (v instanceof Map ? branch(n, v) : { name: n, file: () => Promise.resolve(v) }))),
})

/**
 * Asks for a folder with the browser's own dialog. It must be called by the press itself: a browser
 * opens nothing by itself.
 */
export function chooseFolder(take: (what: Dropped) => void) {
  const input = Object.assign(document.createElement('input'), { type: 'file', multiple: true, webkitdirectory: true, hidden: true })
  input.onchange = () => {
    const what = input.files && given(input.files)
    input.remove()
    if (what) take(what)
  }
  input.oncancel = () => input.remove()
  document.body.append(input) // Safari opens it only when it is on the page
  input.click()
}

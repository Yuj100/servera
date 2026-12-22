import { createContext, useContext } from 'react'

/** What the whole window can do, from any bar, page or shortcut. */
export interface WindowActions {
  /** Search (⌘K): every project, service, page and setting. */
  search: () => void
  /** Add (⇧⌘K): into the open project, or a new project. */
  add: () => void
  /** Asks for a folder of this computer, and puts it online where one stands. */
  folder: () => void
  shortcuts: () => void
  recentlyDeleted: () => void
}

const nothing = () => {}
export const WindowActionsContext = createContext<WindowActions>({ search: nothing, add: nothing, folder: nothing, shortcuts: nothing, recentlyDeleted: nothing })
export const useWindowActions = () => useContext(WindowActionsContext)

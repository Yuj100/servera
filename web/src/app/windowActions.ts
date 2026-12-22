import { createContext, useContext } from 'react'

/** What the whole window can do, from any bar, page or shortcut. */
export interface WindowActions {
  /** Search (⌘K): every project, service, page and setting. */
  search: () => void
  /** Add (⇧⌘K): into the open project, or a new project. */
  add: () => void
  shortcuts: () => void
  recentlyDeleted: () => void
}

const nothing = () => {}
export const WindowActionsContext = createContext<WindowActions>({ search: nothing, add: nothing, shortcuts: nothing, recentlyDeleted: nothing })
export const useWindowActions = () => useContext(WindowActionsContext)

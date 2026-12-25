// What the server says about extensions (docs/architecture/extensions.md), and the pages they send
// (internal/extui/view.go). Kinds are open words: a newer server may say more of them.

import type { components } from './openapi.gen'

type Schemas = components['schemas']

export type Extension = Schemas['Extension']
/** Whether Servera has read the code of exactly this version, and where its file is: "github.com/someone/night-lamp". */
export type ExtensionStanding = Schemas['ExtensionStanding']
/** Something it may do, in Servera's words. */
export type ExtensionGrant = Schemas['ExtensionGrant']
/** How many build servers one may add. */
export type ExtensionBuildServers = Schemas['ExtensionBuildServers']
export type ExtensionSetting = Schemas['ExtensionSetting']
export type CatalogExtension = Schemas['CatalogExtension']
/** What somebody agrees to; `consent` stands for all of it. */
export type ExtensionPreview = Schemas['ExtensionPreview']

export type ExtensionView = Schemas['ExtensionPage']
export type ViewBlock = Schemas['ExtensionPageBlock']
export type ViewRow = Schemas['ExtensionPageRow']
export type ViewState = Schemas['ExtensionPageState']
/** With `at`, a moment: said in the reader's own time instead of `text`. */
export type ViewValue = Schemas['ExtensionPageValue']
export type ViewPlace = Schemas['ExtensionPagePlace']
/** Something to press. `action`, `block`, `row` and `seen` go back as they are here. */
export type ViewButton = Schemas['ExtensionPageButton']
export type ViewField = Schemas['ExtensionPageField']

export type PressInput = Record<string, string | number | boolean | null>

export interface PressOrder {
  /** Made once for a press: sent twice, it is still one. */
  key: string
  page: string
  action: string
  block?: string
  row?: string
  seen: string
  input?: PressInput
}

export type ExtensionPress = Schemas['ExtensionPress']

/** The newest level of blocks this dashboard draws. */
export const VIEW_LEVEL = 1
/** The page an extension opens on. */
export const FIRST_PAGE = 'home'

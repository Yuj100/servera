// What the server says about extensions (docs/architecture/extensions.md), and the pages they send
// (internal/extui/view.go). Kinds and tones are open words: a newer server may say more of them.

/** Whether Servera has read the code of exactly this version, and where its file is: "github.com/someone/night-lamp". */
export interface ExtensionStanding {
  reviewed: boolean
  from: string
}

/** Something it may do, in Servera's words. */
export interface ExtensionGrant {
  permission: string
  title: string
  note: string
}

export interface ExtensionSetting {
  name: string
  label: string
  value?: string
  /** Never sent back; `set` says that there is one. */
  secret: boolean
  required: boolean
  set: boolean
}

export interface Extension {
  id: string
  name: string
  about: string
  version: string
  standing: ExtensionStanding
  state: string
  tone: string
  busy: boolean
  /** How it is, in words: "Running", "Not heard from since 14:02". */
  label: string
  heardAt?: string | null
  /** Without it the pages are the last it sent, and nothing on them can be pressed. */
  answers: boolean
  permissions: ExtensionGrant[]
  projects: Array<{ id: string; name: string }>
  settings: ExtensionSetting[]
  source: string
  publicUrl?: string
  development?: boolean
  projectId?: string
  environmentId?: string
  serviceId?: string
  /** The version that can be updated to. */
  update?: string
  canGoBack: boolean
  /** What it has not taken back yet, while it leaves. */
  left?: string[]
}

export interface CatalogExtension {
  id: string
  name: string
  about: string
  source: string
  installed: boolean
}

export interface ExtensionPreview {
  /** Stands for all that is on this page: what is agreed to is what runs. */
  consent: string
  name: string
  about: string
  version: string
  standing: ExtensionStanding
  image: string
  grants: ExtensionGrant[]
  /** Its permissions hold for projects that somebody chooses. */
  projects: boolean
  settings: ExtensionSetting[]
  links: string[]
  public: boolean
  variables: string[]
  notes: string[]
  /** Against the version that is installed. */
  changes?: Array<{ what: string; from: string; to: string }>
}

// ---- a page ---------------------------------------------------------------------------------------

export interface ViewState {
  tone: string
  busy: boolean
  text?: string
  note?: string
}

export interface ViewField {
  id: string
  kind: string
  label: string
  required?: boolean
  value?: string | number | boolean | null
  max?: number
  least?: number
  most?: number
  options?: Array<{ value: string; label: string }>
}

/** Something to press. `action`, `block`, `row` and `seen` go back as they are here. */
export interface ViewButton {
  action: string
  block?: string
  row?: string
  label: string
  danger?: boolean
  seen: string
  confirm?: string
  submit?: string
  fields?: ViewField[]
}

export interface ViewPlace {
  page?: string
  projectId?: string
  environmentId?: string
  serviceId?: string
  deploymentId?: string
  url?: string
}

export interface ViewValue {
  text: string
  /** A moment, said in the reader's own time instead of `text`. */
  at?: string
}

export interface ViewRow {
  id: string
  title: string
  state?: ViewState
  note?: string
  value?: ViewValue
  open?: ViewPlace
  press?: ViewButton
  menu?: ViewButton[]
}

export interface ViewBlock {
  id: string
  kind: string
  title?: string
  rows?: ViewRow[]
  add?: ViewButton
  empty?: string
  items?: Array<{ label: string; value: ViewValue }>
  unit?: string
  from?: string
  /** Seconds. */
  step?: number
  series?: Array<{ name: string; values: Array<number | null> }>
  lines?: string[]
}

export interface ExtensionView {
  page: string
  title: string
  under?: string
  state?: ViewState
  main?: ViewButton
  second?: ViewButton
  menu?: ViewButton[]
  blocks: ViewBlock[]
}

// ---- a press --------------------------------------------------------------------------------------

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

export interface ExtensionPress {
  id: string
  /** waiting, taken, done, failed, not-taken or unknown. */
  state: string
  say?: string
  open?: ViewPlace
  fields?: Record<string, string>
}

/** The newest level of blocks this dashboard draws. */
export const VIEW_LEVEL = 1
/** The page an extension opens on. */
export const FIRST_PAGE = 'home'

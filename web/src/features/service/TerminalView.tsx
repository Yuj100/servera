import { FitAddon } from '@xterm/addon-fit'
import { Terminal, type ITheme } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { KeyRow } from './KeyRow'
import { execURL, fromBase64, toBase64, whyRefused, type End, type ExecMessage, type TerminalMode } from './terminalProtocol'
import { isReport, sequence, withCtrl } from './terminalKeys'
import { terminalTheme } from './terminalTheme'

const SHOW_CURSOR = '\x1b[?25h'
const HIDE_CURSOR = '\x1b[?25l'
/** Turns off what a program had switched on: the mouse, its colours, its key modes. */
const TIDY = '\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[!p'
/** Leaves a program's own screen, for what was there before it. */
const LEAVE_SCREEN = '\x1b[?1049l'

/** The terminal's colours from the dashboard's own, so it follows the light and dark appearance. */
function themeFromPage(): ITheme {
  const css = getComputedStyle(document.documentElement)
  const v = (name: string) => css.getPropertyValue(name).trim()
  const tokens = { bg: v('--bg'), fg: v('--fg'), fgMuted: v('--fg-muted'), danger: v('--danger'), success: v('--success'), warning: v('--warning') }
  return terminalTheme(tokens, document.documentElement.dataset.theme !== 'light')
}

/**
 * A terminal as large as its box, on the service's container. Another `session` starts a new shell under
 * what is there; another mode or replica starts on a clean screen.
 */
export default function TerminalView({
  serviceId,
  environmentId,
  mode,
  replica,
  session,
  onLive,
  onEnd,
  onAgain,
  onLeave,
}: {
  serviceId: string
  environmentId: string
  mode: TerminalMode
  replica: number
  session: number
  /** The container answered. */
  onLive: () => void
  /** `blank` says that there is nothing on the screen to read. */
  onEnd: (end: End, blank: boolean) => void
  /** Enter was pressed after the end. */
  onAgain: () => void
  /** The one way out that a program cannot take for itself. */
  onLeave: () => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const terminal = useRef<Terminal | null>(null)
  const live = useRef(false)
  const target = useRef('')
  const written = useRef(false)
  const calls = useRef({ onLive, onEnd, onAgain, onLeave })
  useLayoutEffect(() => {
    calls.current = { onLive, onEnd, onAgain, onLeave }
  })
  // Pressed on the row of keys, and meant for what is typed next.
  const [ctrl, setCtrl] = useState(false)
  const held = useRef(false)
  const hold = (down: boolean) => {
    held.current = down
    setCtrl(down)
  }

  useEffect(() => {
    const el = box.current
    if (!el) return
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim() || 'monospace',
      fontSize: 13,
      lineHeight: 1.25,
      scrollback: 5000,
      theme: themeFromPage(),
      // A program that picks its own colours (a prompt, ls, htop) stays readable on either background.
      minimumContrastRatio: 4.5,
      // Without it a screen reader finds a field and none of what is written.
      screenReaderMode: true,
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    term.textarea?.setAttribute('aria-description', 'Control, Shift and Escape leave the terminal')
    // While it keeps that copy, xterm drops what comes without a key: dictation, an emoji, a word a phone offers.
    let key = -Infinity
    term.textarea?.addEventListener('keydown', (e) => (key = e.timeStamp), { capture: true })
    term.textarea?.addEventListener('input', (e) => {
      const { data, inputType, isComposing } = e as InputEvent
      if (data && inputType === 'insertText' && !isComposing && e.timeStamp - key > 50) term.input(data)
    })
    fit.fit()

    // After the end the keys are the page's again, and Enter starts over: not the Enter of a line that
    // was still being typed for the shell that is gone.
    let typed = 0
    term.attachCustomKeyEventHandler((e) => {
      if (e.key === 'Escape' && e.ctrlKey && e.shiftKey) {
        if (e.type === 'keydown') calls.current.onLeave()
        return false
      }
      const rested = e.timeStamp - typed > 1000
      if (e.type === 'keydown') typed = e.timeStamp
      if (live.current) return true
      if (e.type === 'keydown' && e.key === 'Enter' && rested) calls.current.onAgain()
      return false
    })

    const size = new ResizeObserver(() => fit.fit())
    size.observe(el)
    const theme = new MutationObserver(() => {
      term.options.theme = themeFromPage()
    })
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    terminal.current = term
    return () => {
      size.disconnect()
      theme.disconnect()
      term.dispose()
      terminal.current = null
    }
  }, [])

  useEffect(() => {
    const term = terminal.current
    if (!term) return
    if (target.current !== `${mode} ${replica}`) {
      target.current = `${mode} ${replica}`
      written.current = false
      term.reset()
    }
    term.write(HIDE_CURSOR)
    term.focus()

    const url = execURL(serviceId, environmentId, mode, replica, term.cols, term.rows)
    const ws = new WebSocket(url)
    let answered = false
    const refusal: Uint8Array[] = []
    let used = false
    let over = false
    const send = (m: object) => {
      if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(m))
    }
    const end = (e: End) => {
      if (over) return
      over = true
      live.current = false
      // Once what came before it is on the screen.
      term.write('', () => {
        if (terminal.current === term) term.write((term.buffer.active.type === 'alternate' ? LEAVE_SCREEN : '') + TIDY + HIDE_CURSOR)
      })
      calls.current.onEnd(e, !written.current || e.by === 'no shell')
    }
    const print = (bytes: Uint8Array) => {
      if (!answered) {
        answered = true
        // Under what an earlier session wrote, on a line of its own.
        term.write((written.current && term.buffer.active.cursorX > 0 ? '\r\n' : '') + SHOW_CURSOR)
        calls.current.onLive()
      }
      written.current = true
      term.write(bytes)
    }
    ws.onopen = () => {
      live.current = true
      send({ type: 'resize', cols: term.cols, rows: term.rows })
    }
    ws.onmessage = (ev) => {
      let m: ExecMessage
      try {
        m = JSON.parse(String(ev.data)) as ExecMessage
      } catch {
        return
      }
      if ((m.type === 'stdout' || m.type === 'stderr') && m.data) {
        const bytes = fromBase64(m.data)
        // Docker's words for a program that the image does not have. The exit code after them says whether they are needed.
        if (!answered && (refusal.length > 0 || new TextDecoder().decode(bytes).startsWith('OCI runtime exec failed'))) refusal.push(bytes)
        else print(bytes)
      } else if (m.type === 'exit') {
        const noShell = mode === 'shell' && !used && (m.code === 126 || m.code === 127)
        if (!noShell) refusal.forEach(print)
        end(noShell ? { by: 'no shell' } : { by: 'exit', code: m.code ?? 0 })
      } else if (m.type === 'error') end({ by: 'error', message: m.message || 'The terminal could not start' })
    }
    ws.onclose = () => {
      if (live.current) end({ by: 'loss' })
      else void whyRefused(url).then(end)
    }
    const typing = term.onData((d) => {
      // What the terminal answers by itself is nothing that was typed.
      const own = isReport(d)
      if (!own) used = true
      send({ type: 'stdin', data: toBase64(held.current ? withCtrl(d) : d) })
      if (!own) hold(false)
    })
    const resizing = term.onResize(({ cols, rows }) => send({ type: 'resize', cols, rows }))
    return () => {
      over = true
      live.current = false
      typing.dispose()
      resizing.dispose()
      ws.onopen = ws.onmessage = ws.onclose = null
      send({ type: 'eof' })
      ws.close()
    }
  }, [serviceId, environmentId, mode, replica, session])

  // letter-spacing: the page's slight negative tracking (for Inter) made xterm measure a cell
  // narrower than the glyphs it then draws, which cut the last column off.
  return (
    <div className="flex h-full flex-col">
      <div ref={box} role="group" aria-label="Terminal" className="min-h-0 flex-1 [letter-spacing:normal]" />
      <KeyRow
        ctrl={ctrl}
        onCtrl={() => hold(!ctrl)}
        onKey={(key) => {
          const term = terminal.current
          term?.input(sequence(key, { ctrl, application: term.modes.applicationCursorKeysMode }))
        }}
      />
    </div>
  )
}

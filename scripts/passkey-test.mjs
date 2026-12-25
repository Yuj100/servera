#!/usr/bin/env node
// Passkeys end to end (ADR 0111, ADR 0130): the real server on a throwaway PostgreSQL, and the real pages in a hidden
// Chrome whose passkeys come from a virtual authenticator (DevTools protocol, WebAuthn domain). Nothing of
// the person's browser or keychain is touched.
//
//   node scripts/passkey-test.mjs            needs Docker, Go, Node 22+, Chrome and a built web/dist
//   CHROME=/path/to/chrome PORT=8260 SHOTS=/some/dir node scripts/passkey-test.mjs
//   DATABASE_URL=postgres://… node scripts/passkey-test.mjs    without Docker: a database of its own on that
//                                                              server, dropped at the end; needs psql
import { execFileSync, spawn } from 'node:child_process'
import { createHash, generateKeyPairSync, randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const dir = mkdtempSync(join(tmpdir(), 'servera-passkeys-'))
const CHROME = process.env.CHROME ?? (process.platform === 'darwin' ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' : 'google-chrome')
const SHOTS = process.env.SHOTS
const PASSWORD = 'correct-horse-battery'
const OWNER = 'owner@example.com'
const MEMBER = 'member@example.com'

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
let passed = 0
const failures = []
function check(what, ok, saw) {
  if (ok) {
    passed++
    console.log(`ok    ${what}`)
  } else {
    failures.push(what)
    console.log(`FAIL  ${what}${saw === undefined ? '' : `\n      saw: ${typeof saw === 'string' ? saw : JSON.stringify(saw)}`}`)
  }
}
async function until(what, fn, ms = 10_000) {
  const end = Date.now() + ms
  let last
  while (Date.now() < end) {
    last = await fn().catch((err) => void (last = String(err)))
    if (last) return last
    await sleep(60)
  }
  throw new Error(`waited ${ms / 1000} s for ${what}`)
}
const freePort = (from) =>
  new Promise((resolve) => {
    const s = createServer()
    s.once('error', () => resolve(freePort(from + 1)))
    s.listen(from, '127.0.0.1', () => s.close(() => resolve(from)))
  })

// ---- the server ------------------------------------------------------------------------------------------

const cleanups = []
const docker = (...args) => execFileSync('docker', args, { encoding: 'utf8' }).trim()
/** Where the database is, and one statement in it. */
function database() {
  if (process.env.DATABASE_URL) {
    const psql = (url, q) => execFileSync('psql', [String(url), '-Atqc', q], { encoding: 'utf8' }).trim()
    const name = `passkeys_${randomBytes(6).toString('hex')}`
    const own = new URL(process.env.DATABASE_URL)
    own.pathname = `/${name}`
    psql(process.env.DATABASE_URL, `CREATE DATABASE ${name}`)
    cleanups.push(() => psql(process.env.DATABASE_URL, `DROP DATABASE ${name} WITH (FORCE)`))
    return { databaseURL: () => String(own), sql: (q) => psql(own, q) }
  }
  const container = docker('run', '--detach', '--publish', '127.0.0.1::5432', '--tmpfs', '/var/lib/postgresql', '--env', 'POSTGRES_PASSWORD=postgres', 'postgres:18-alpine')
  cleanups.push(() => docker('rm', '--force', '--volumes', container))
  return {
    databaseURL: () => `postgres://postgres:postgres@${docker('port', container, '5432/tcp')}/postgres?sslmode=disable`,
    sql: (q) => docker('exec', container, 'psql', '-h', '127.0.0.1', '-U', 'postgres', '-Atqc', q),
  }
}
const { databaseURL, sql } = database()

const PORT = await freePort(Number(process.env.PORT ?? 8260))
const HERE = `http://localhost:${PORT}`
const setupToken = randomBytes(16).toString('hex')
let server
async function startServer() {
  server = spawn(join(dir, 'servera-server'), [], {
    env: {
      PATH: process.env.PATH,
      HOME: dir,
      SERVERA_DATABASE_URL: databaseURL(),
      SERVERA_SECRET_KEY: secret,
      SERVERA_SETUP_TOKEN: setupToken,
      SERVERA_LISTEN: `127.0.0.1:${PORT}`,
      SERVERA_STORAGE_GATEWAY_LISTEN: `127.0.0.1:${GATEWAY}`,
      SERVERA_EXTENSIONS_LISTEN: `127.0.0.1:${EXTENSIONS}`,
      SERVERA_DATA_DIR: join(dir, 'data'),
      SERVERA_DOOR: 'none',
      SERVERA_PANEL_DOMAIN: 'servera.k7f3q.example.test',
      SERVERA_BASE_DOMAIN: 'k7f3q.example.test',
      SERVERA_UPDATE_CHECK: 'off',
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  let log = ''
  server.stdout.on('data', (d) => (log += d))
  server.stderr.on('data', (d) => (log += d))
  await until('the server', () => fetch(`${HERE}/api/v1/setup`).then((r) => r.ok), 30_000).catch((err) => {
    throw new Error(`${err.message}\n${log.slice(-2000)}`)
  })
}
const stopServer = () =>
  new Promise((done) => {
    const s = server
    if (!s || s.exitCode !== null || s.signalCode !== null) return done()
    const hard = setTimeout(() => s.kill('SIGKILL'), 5000)
    s.once('exit', () => (clearTimeout(hard), done()))
    s.kill('SIGTERM')
  })
cleanups.push(stopServer)
const restart = () => stopServer().then(startServer)
const secret = randomBytes(32).toString('base64')
const GATEWAY = 0 // any free one: nothing here uses it
const EXTENSIONS = await freePort(PORT + 1)

// ---- the browser -------------------------------------------------------------------------------------------

/** One page with an authenticator of its own, and with cookies of its own or those of the page it is beside. */
class Page {
  static async open(chrome, beside) {
    const { browserContextId } = beside ?? (await chrome.send('Target.createBrowserContext'))
    const { targetId } = await chrome.send('Target.createTarget', { url: 'about:blank', browserContextId, newWindow: true, width: 1280, height: 860 })
    const { sessionId } = await chrome.send('Target.attachToTarget', { targetId, flatten: true })
    const page = new Page()
    page.browserContextId = browserContextId
    page.send = (method, params) => chrome.send(method, params, sessionId)
    page.on = (event, fn) => chrome.on(sessionId, event, fn)
    page.posts = []
    chrome.on(sessionId, 'Network.requestWillBeSent', ({ request }) => request.method === 'POST' && page.posts.push({ path: new URL(request.url).pathname, body: request.postData }))
    await page.send('Page.enable')
    await page.send('Runtime.enable')
    await page.send('Network.enable')
    // Several pages are open, and each is to move and to answer as if it were the one in front.
    await page.send('Emulation.setFocusEmulationEnabled', { enabled: true })
    // The person's clipboard is not this page's, and each question the browser is asked is noted.
    await page.send('Page.addScriptToEvaluateOnNewDocument', {
      source: `Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => {} } });
        window.asked = [];
        window.told = [];
        window.forgotten = [];
        if (window.PublicKeyCredential?.signalUnknownCredential) {
          const signal = PublicKeyCredential.signalUnknownCredential.bind(PublicKeyCredential);
          PublicKeyCredential.signalUnknownCredential = (o) => { window.forgotten.push(o); return signal(o) };
        }
        addEventListener('DOMContentLoaded', () => new MutationObserver(() => {
          for (const a of document.querySelectorAll('[role=alert]')) if (a.innerText && window.told.at(-1) !== a.innerText) window.told.push(a.innerText);
        }).observe(document, { subtree: true, childList: true, characterData: true }));
        if (navigator.credentials) {
          const get = navigator.credentials.get.bind(navigator.credentials);
          navigator.credentials.get = (o) => { window.asked.push(o.mediation ?? 'button'); return get(o) };
        }`,
    })
    await page.send('WebAuthn.enable', { enableUI: false })
    await page.authenticator()
    return page
  }

  async authenticator(more = {}) {
    if (this.auth) await this.send('WebAuthn.removeVirtualAuthenticator', { authenticatorId: this.auth })
    const { authenticatorId } = await this.send('WebAuthn.addVirtualAuthenticator', {
      options: { protocol: 'ctap2', ctap2Version: 'ctap2_1', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: false, ...more },
    })
    this.auth = authenticatorId
  }
  /** Whether the person answers the browser's questions, from the next one on: one that waits already goes on waiting. */
  answers = (enabled) => this.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId: this.auth, enabled })
  verifies = (isUserVerified) => this.send('WebAuthn.setUserVerified', { authenticatorId: this.auth, isUserVerified })
  /** A passkey of localhost that Servera has never seen: another program of the same computer made it. */
  async holdAnothers() {
    const privateKey = generateKeyPairSync('ec', { namedCurve: 'P-256' }).privateKey.export({ type: 'pkcs8', format: 'der' }).toString('base64')
    const credential = { credentialId: randomBytes(16).toString('base64'), isResidentCredential: true, rpId: 'localhost', userHandle: randomBytes(16).toString('base64'), privateKey, signCount: 0 }
    await this.send('WebAuthn.addCredential', { authenticatorId: this.auth, credential })
  }
  credentials = async () => (await this.send('WebAuthn.getCredentials', { authenticatorId: this.auth })).credentials

  async run(expression) {
    const r = await this.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true })
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text)
    return r.result.value
  }
  text = () => this.run('document.body.innerText')
  /** What a button or a row is called, as a person or a screen reader has it. */
  button = (name) =>
    `[...document.querySelectorAll('button, [role=menuitem]')].filter((b) => b.offsetParent && !b.closest('[aria-hidden=true]')).find((b) => (b.getAttribute('aria-label') ?? b.innerText.trim()) === ${JSON.stringify(name)} || (b.hasAttribute('aria-expanded') && b.innerText.trim().startsWith(${JSON.stringify(name)})))`
  has = (name) => this.run(`!!(${this.button(name)})`)
  async press(name) {
    await this.send('Page.bringToFront')
    await until(`"${name}"`, () => this.has(name))
    // Where the mouse is moved to and pressed, as by a person.
    const at = await this.run(`(() => { const b = ${this.button(name)}; b.scrollIntoView({ block: 'nearest' }); const r = b.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 } })()`)
    for (const type of ['mousePressed', 'mouseReleased']) await this.send('Input.dispatchMouseEvent', { type, ...at, button: 'left', clickCount: 1 })
  }
  async key(key) {
    const codes = { Tab: 9, Enter: 13, Escape: 27, ' ': 32 }
    const text = key === 'Enter' ? '\r' : key === ' ' ? ' ' : undefined
    for (const type of ['keyDown', 'keyUp']) await this.send('Input.dispatchKeyEvent', { type, key, code: key === ' ' ? 'Space' : key, windowsVirtualKeyCode: codes[key], ...(type === 'keyDown' && { text }) })
    await sleep(60)
  }
  /** Goes there with Tab alone. */
  async tabTo(name) {
    for (let i = 0; i < 30; i++) {
      if ((await this.at()) === name) return
      await this.key('Tab')
    }
    throw new Error(`Tab does not lead to "${name}"`)
  }
  /** What has the keyboard. */
  at = () => this.run(`document.activeElement?.innerText?.trim() || document.activeElement?.id || document.activeElement?.tagName`)
  async fill(selector, value) {
    await until(selector, () => this.run(`!!document.querySelector(${JSON.stringify(selector)})`))
    await this.run(`(() => { const i = document.querySelector(${JSON.stringify(selector)}); i.focus(); i.select() })()`)
    await this.send('Input.insertText', { text: value })
  }
  /** What was said as an alert since the page opened, also when it is gone again. */
  told = (text) => until(`to be told "${text}"`, async () => (await this.run('window.told')).some((t) => t.includes(text)))
  says = (text, ms) => until(`the words "${text}"`, async () => (await this.text()).includes(text), ms)
  async go(url) {
    await this.send('Page.navigate', { url })
    await until(url, () => this.run(`document.readyState === 'complete' && !!document.querySelector('h1, h2, form')`))
  }
  api = (method, path, body) =>
    this.run(`fetch('/api/v1${path}', { method: '${method}', headers: { 'Content-Type': 'application/json' }, body: ${body === undefined ? 'undefined' : JSON.stringify(typeof body === 'string' ? body : JSON.stringify(body))} })
      .then(async (r) => ({ status: r.status, text: await r.text() }))`)
  who = async () => {
    const r = await this.api('GET', '/me')
    return r.status === 200 ? JSON.parse(r.text).user.email : null
  }
  signedIn = (email) => until(`${email} signed in`, async () => (await this.run('location.pathname')) !== '/login' && (await this.who()) === email)
  signOut = async () => {
    await this.answers(false)
    await this.api('POST', '/auth/logout')
    await this.go(`${await this.run('location.origin')}/login`)
    await until('the sign-in page', () => this.has('Sign In'))
  }
  /** A look at one state of the page: light, dark and on a phone. */
  views = async (name) => {
    await this.shot(name)
    await this.shot(`${name}-dark`, { dark: true })
    await this.shot(`${name}-phone`, { width: 390, height: 844 })
  }
  /** The clock of the page, set forward. */
  later = (minutes) => this.run(`(() => { const now = Date.now; Date.now = () => now() + ${minutes * 60_000} })()`)
  /** What the page does when it is looked at again. */
  lookedAt = async () => {
    await this.run(`document.dispatchEvent(new Event('visibilitychange'))`)
    await sleep(400)
  }
  /** The person's finger, for the questions of one kind that follow: it comes with window.touch(). */
  hold = (kind) =>
    this.run(`(() => { const ask = navigator.credentials.${kind}.bind(navigator.credentials); navigator.credentials.${kind} = async (o) => { await new Promise((r) => (window.touch = r)); o.signal?.throwIfAborted(); return ask(o) } })()`)
  waitSuggesting = () => until('the suggestion', () => this.run(`window.asked.includes('conditional')`))
  async shot(name, { width = 1280, height = 860, dark = false } = {}) {
    if (!SHOTS) return
    mkdirSync(SHOTS, { recursive: true })
    await this.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 2, mobile: width < 600 })
    await this.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' }] })
    await sleep(500)
    writeFileSync(join(SHOTS, `${name}.png`), Buffer.from((await this.send('Page.captureScreenshot')).data, 'base64'))
    await this.send('Emulation.clearDeviceMetricsOverride')
    await this.send('Emulation.setEmulatedMedia', { features: [] })
  }
}

async function startChrome() {
  const chrome = spawn(
    CHROME,
    // Its own profile and a pretended keychain, which is all gone at the end.
    ['--headless=new', '--remote-debugging-port=0', `--user-data-dir=${join(dir, 'chrome')}`, '--use-mock-keychain', '--password-store=basic', '--no-first-run', '--no-default-browser-check',
      '--disable-extensions', '--disable-sync', '--disable-background-networking', '--disable-component-update', '--disable-default-apps', '--disable-background-timer-throttling', '--disable-renderer-backgrounding', '--disable-backgrounding-occluded-windows', 'about:blank'],
    { stdio: ['ignore', 'ignore', 'pipe'] },
  )
  cleanups.push(() => new Promise((done) => (chrome.exitCode !== null ? done() : (chrome.once('exit', done), chrome.kill()))))
  const address = await new Promise((resolve, reject) => {
    let out = ''
    chrome.stderr.on('data', (d) => {
      out += d
      const m = /DevTools listening on (ws:\S+)/.exec(out)
      if (m) resolve(m[1])
    })
    chrome.once('error', reject)
    chrome.once('exit', () => reject(new Error(`Chrome ended: ${out.slice(-500)}`)))
  })
  const ws = new WebSocket(address)
  await new Promise((r, e) => ((ws.onopen = r), (ws.onerror = e)))
  let id = 0
  const waiting = new Map()
  const listeners = []
  ws.onmessage = ({ data }) => {
    const m = JSON.parse(data)
    if (m.id) {
      const w = waiting.get(m.id)
      waiting.delete(m.id)
      if (m.error) w.reject(new Error(`${w.method}: ${m.error.message}`))
      else w.resolve(m.result)
    } else for (const l of listeners) if (l.session === m.sessionId && l.event === m.method) l.fn(m.params)
  }
  return {
    send: (method, params = {}, sessionId) =>
      new Promise((resolve, reject) => {
        waiting.set(++id, { resolve, reject, method })
        ws.send(JSON.stringify({ id, method, params, sessionId }))
      }),
    on: (session, event, fn) => listeners.push({ session, event, fn }),
  }
}

// ---- what a person does -------------------------------------------------------------------------------------

async function main() {
  execFileSync('go', ['build', '-o', join(dir, 'servera-server'), './cmd/servera-server'], { cwd: root, stdio: 'inherit' })
  await until('PostgreSQL', async () => sql('SELECT 1') === '1', 30_000)
  mkdirSync(join(dir, 'data'), { recursive: true })
  await startServer()
  const chrome = await startChrome()
  const page = await Page.open(chrome)
  await page.go(`${HERE}/`)
  const setup = await page.api('POST', '/setup', { setupToken, name: 'Owner', email: OWNER, password: PASSWORD })
  if (setup.status !== 201) throw new Error(`setup: ${JSON.stringify(setup)}`)

  // Adding one, in Settings → You.
  await page.go(`${HERE}/settings/you`)
  await page.says('Two-step sign-in')
  await until('the row', () => page.has('Add a Passkey'))
  await page.shot('you-none')
  await page.press('Add a Passkey')
  await page.fill('#identity-password', 'not-the-password')
  await page.press('Continue')
  await page.says('The password is not right')
  check('a wrong password adds nothing', (await page.credentials()).length === 0)
  await page.shot('add-wrong-password')
  await page.fill('#identity-password', PASSWORD)
  await page.answers(true)
  await page.press('Continue')
  await page.says('Not used yet')
  const [key] = await page.credentials()
  check('the passkey is made for this host, and found without an email', key?.rpId === 'localhost' && key.isResidentCredential, key)
  await page.shot('you-one')
  await page.shot('you-one-dark', { dark: true })
  await page.shot('you-one-phone', { width: 390, height: 844 })

  // The same device a second time.
  await page.press('Add a Passkey')
  await page.fill('#identity-password', PASSWORD)
  await page.press('Continue')
  await page.says('This device already has a passkey for this account.')
  check('a second one on the same device is refused by the device', (await page.credentials()).length === 1)
  await page.shot('add-twice')

  // The suggestion in the email field.
  await page.signOut()
  check('signed out', (await page.who()) === null)
  await page.waitSuggesting()
  check('the email field takes passkeys', (await page.run(`document.querySelector('[name=email]').autocomplete`)) === 'username webauthn')
  await page.shot('sign-in')
  await page.shot('sign-in-dark', { dark: true })
  await page.shot('sign-in-phone', { width: 390, height: 844 })
  await page.answers(true)
  await page.go(`${HERE}/login`)
  await page.signedIn(OWNER)
  check('the suggestion signs in, and nothing was pressed', JSON.stringify(await page.run('window.asked')) === '["conditional"]', await page.run('window.asked'))

  // The button. The suggestion that waited is taken back for it.
  await page.signOut()
  await page.waitSuggesting()
  await page.answers(true)
  await page.press('Use a Passkey')
  await page.signedIn(OWNER)
  check('the button signs in', (await page.run('window.asked')).slice(0, 2).join() === 'conditional,button', await page.run('window.asked'))

  // With two-step sign-in on, the password asks for a code and the passkey does not.
  sql(`UPDATE users SET totp_enabled_at=now() WHERE email='${OWNER}'`)
  await page.signOut()
  const twoStep = await page.api('POST', '/auth/login', { email: OWNER, password: PASSWORD })
  await page.waitSuggesting()
  await page.answers(true)
  await page.press('Use a Passkey')
  await page.signedIn(OWNER)
  check('a passkey is both steps: no code after it', twoStep.text.includes('"twoStep":true'), twoStep)
  sql(`UPDATE users SET totp_enabled_at=NULL WHERE email='${OWNER}'`)

  // The answer that signed in, sent again.
  const used = page.posts.filter((p) => p.path.endsWith('/auth/passkey/login')).at(-1).body
  await page.signOut()
  const replay = await page.api('POST', '/auth/passkey/login', used)
  check('a used challenge is refused', replay.status === 401 && replay.text.includes('expired'), replay)

  // The server starts anew while the page waits with its challenge.
  await page.waitSuggesting()
  await restart()
  await page.answers(true)
  await page.press('Use a Passkey')
  await page.told('The sign-in expired: try again.')
  await page.signedIn(OWNER)
  check('after a restart the old challenge says so, and the next one works', true)

  // A device that does not verify its user.
  await page.signOut()
  await page.verifies(false)
  await page.answers(true)
  await page.press('Use a Passkey')
  await sleep(1500)
  check('a device that cannot verify its user does not get in, and is not asked over and over', (await page.who()) === null && (await page.run('window.asked.length')) <= 3, await page.run('window.asked'))
  const unverified = await page.run(`(async () => {
    const { publicKey } = await (await fetch('/api/v1/auth/passkey/options', { method: 'POST' })).json()
    publicKey.userVerification = 'discouraged'
    const c = await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey), mediation: 'optional' })
    const r = await fetch('/api/v1/auth/passkey/login', { method: 'POST', body: JSON.stringify({ credential: c.toJSON() }) })
    return { status: r.status, text: await r.text() }
  })()`).catch((err) => ({ status: 0, text: String(err) }))
  check('nor does a page that hides it from the server', unverified.status === 401 && unverified.text.includes('did not check'), unverified)
  await page.verifies(true)

  // The other name of the same installation: a passkey is not for it.
  await page.answers(false)
  const elsewhere = `http://servera.localhost:${PORT}`
  await page.go(`${elsewhere}/login`)
  await until('the button there', () => page.has('Use a Passkey'))
  await page.answers(true)
  await page.press('Use a Passkey')
  await sleep(1500)
  check('at another host the passkey does not sign in', (await page.who()) === null && (await page.run('location.pathname')) === '/login')
  const crossed = await page.run(`(async () => {
    const { publicKey } = await (await fetch('/api/v1/auth/passkey/options', { method: 'POST' })).json()
    return publicKey.rpId
  })()`)
  check('its challenge is for its own name', crossed === 'servera.localhost', crossed)
  // The other name's challenge, answered at this one with this one's passkey: only the host is wrong. The
  // pages in between are bare answers of the API, so nothing asks for another challenge.
  const bare = async (origin) => {
    await page.send('Page.navigate', { url: `${origin}/api/v1/setup` })
    await until(origin, () => page.run(`location.origin === ${JSON.stringify(origin)} && document.readyState === 'complete'`))
  }
  const answer = (publicKey) =>
    page.run(`navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(${JSON.stringify(publicKey)}) }).then((c) => JSON.stringify({ credential: c.toJSON() }))`)
  await bare(elsewhere)
  const theirs = JSON.parse((await page.api('POST', '/auth/passkey/options')).text).publicKey
  await bare(HERE)
  const made = await answer({ ...theirs, rpId: 'localhost' })
  await bare(elsewhere)
  const strange = await page.api('POST', '/auth/passkey/login', made)
  check('a fresh answer made at another host is refused', strange.status === 401 && !strange.text.includes('expired'), strange)
  await page.go(`http://127.0.0.1:${PORT}/login`)
  await until('the sign-in page', () => page.has('Sign In'))
  await sleep(300)
  check('at a bare IP nothing offers a passkey', !(await page.has('Use a Passkey')) && (await page.run('window.asked.length')) === 0)
  await page.fill('[name=email]', OWNER)
  await page.fill('[name=password]', PASSWORD)
  await page.press('Sign In')
  await page.signedIn(OWNER)
  await page.go(`http://127.0.0.1:${PORT}/settings/you`)
  await page.says('Two-step sign-in')
  const atIP = await page.text()
  check('the list is there all the same, with nothing to add', atIP.includes('Passkeys') && !(await page.has('Add a Passkey')), atIP)

  // A server that starts has counted no sign-in yet: there are ten a minute, and this goes faster.
  await restart()

  // Another program of this computer has a passkey too: the browser offers it here, since a host has no port.
  const visitor = await Page.open(chrome)
  await visitor.holdAnothers()
  await visitor.go(`${HERE}/login`)
  await visitor.waitSuggesting()
  await visitor.answers(true)
  await visitor.press('Use a Passkey')
  await visitor.told('not one of this installation')
  await sleep(1000)
  check('the passkey of another program is refused, and the browser keeps it', (await visitor.credentials()).length === 1 && (await visitor.run('window.forgotten.length')) === 0, await visitor.run('window.forgotten'))
  // One thing went wrong at a time.
  await visitor.answers(false)
  await visitor.fill('[name=email]', OWNER)
  await visitor.fill('[name=password]', 'not-the-password')
  await visitor.press('Sign In')
  await visitor.says('The email or the password is not right.')
  check('what the passkey was refused for is gone once the form is sent', !(await visitor.text()).includes('not one of this installation'), await visitor.text())
  await visitor.shot('sign-in-wrong-password')
  await visitor.answers(true)
  await visitor.press('Use a Passkey')
  await visitor.says('not one of this installation')
  check('and the other way round', !(await visitor.text()).includes('is not right'), await visitor.text())
  await visitor.answers(false)
  await visitor.press('Sign In')
  await visitor.says('The email or the password is not right.')
  await visitor.press('Forgot it?')
  await visitor.says('Reset Your Password')
  check('the way back in says that it takes the passkeys', (await visitor.text()).includes('removes your passkeys'))
  await visitor.shot('locked-out')

  // Two pages of a browser that was never here open at once: they have one cookie between them.
  const tab = await Page.open(chrome)
  const tab2 = await Page.open(chrome, tab)
  const tabs = [tab, tab2]
  const at = Date.now() + 2500
  for (const t of tabs) {
    await t.holdAnothers()
    // Both ask at the same moment, before either has its answer.
    await t.send('Page.addScriptToEvaluateOnNewDocument', {
      source: `const send = window.fetch.bind(window); window.fetch = async (to, o) => { if (String(to).endsWith('/auth/passkey/options')) while (Date.now() < ${at}) await new Promise((r) => setTimeout(r)); return send(to, o) }`,
    })
  }
  await Promise.all(tabs.map((t) => t.go(`${HERE}/login`)))
  for (const t of tabs) await t.waitSuggesting()
  for (const t of tabs) {
    await t.answers(true)
    await t.press('Use a Passkey')
    await until('an answer', () => t.run('window.told.length'))
  }
  const answers = await Promise.all(tabs.map((t) => t.run('window.told[0]')))
  check('two pages that open at once do not spoil each other', answers.every((a) => a.includes('not one of this installation')), answers)

  // A second account, with a device of its own.
  await restart()
  const other = await Page.open(chrome)
  sql(`INSERT INTO users (id,email,name,password_hash) SELECT gen_random_uuid(), '${MEMBER}', 'Member', password_hash FROM users WHERE email='${OWNER}'`)
  await other.go(`${HERE}/login`)
  await other.waitSuggesting()
  await other.fill('[name=email]', MEMBER)
  await other.fill('[name=password]', PASSWORD)
  await other.press('Sign In')
  await other.signedIn(MEMBER)
  await other.go(`${HERE}/settings/you`)
  await other.press('Add a Passkey')
  await other.fill('#identity-password', PASSWORD)
  await other.answers(true)
  await other.press('Continue')
  await other.says('Not used yet')
  await other.signOut()
  await other.answers(true)
  await other.press('Use a Passkey')
  await other.signedIn(MEMBER)
  check('each account gets in with its own passkey', (await other.who()) === MEMBER)
  await restart()
  await page.answers(false)
  await page.go(`${HERE}/login`)
  const [ofOther] = await other.credentials()
  check('the two are different', ofOther.credentialId !== key.credentialId && ofOther.userHandle !== key.userHandle)
  const names = await page.run(`(async () => {
    const { publicKey } = await (await fetch('/api/v1/auth/passkey/options', { method: 'POST' })).json()
    return publicKey.allowCredentials === undefined
  })()`)
  check('a page is told of nobody’s passkey', names)

  // A page that waited long changes its challenge, but never takes a question away from who answers it.
  const asked = () => page.run('window.asked.join()')
  await page.waitSuggesting()
  await page.later(3)
  await page.send('Input.dispatchMouseEvent', { type: 'mousePressed', x: 5, y: 5, button: 'left', clickCount: 1 })
  await page.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: 5, y: 5, button: 'left', clickCount: 1 })
  await page.lookedAt()
  check('while somebody is there, the suggestion stays', (await asked()) === 'conditional', await asked())
  await page.later(3)
  await page.lookedAt()
  check('left alone it is made anew', (await asked()) === 'conditional,conditional', await asked())
  await page.hold('get')
  await page.press('Use a Passkey')
  await until('the question', () => page.run('!!window.touch'))
  await page.later(3)
  await page.lookedAt()
  await page.answers(true)
  await page.run('window.touch()')
  await page.signedIn(OWNER)
  check('the question of the button waits for its finger', (await asked()) === 'conditional,conditional,button', await asked())
  await page.signOut()

  // Removing the owner's, while another browser is signed in with it.
  await page.answers(true)
  await page.press('Use a Passkey')
  await page.signedIn(OWNER)
  const copy = (await page.credentials()).find((c) => c.credentialId === key.credentialId)
  const desk = await Page.open(chrome)
  await desk.go(`${HERE}/login`)
  await desk.waitSuggesting()
  await desk.fill('[name=email]', OWNER)
  await desk.fill('[name=password]', PASSWORD)
  await desk.press('Sign In')
  await desk.signedIn(OWNER)
  await desk.go(`${HERE}/settings/you`)
  await desk.press('Passkeys')
  const row = await desk.run(`document.querySelector('.animate-expand button[aria-label^="More for"]').getAttribute('aria-label')`)
  const menu = async (item) => {
    // A dialog that closes keeps the keyboard until it is gone.
    await until('the page without a dialog', () => desk.run(`!document.querySelector('[role=dialog]') && !document.body.style.pointerEvents`))
    await desk.run(`document.querySelector('.animate-expand button[aria-label^="More for"]').focus()`)
    await desk.send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, text: '\r' })
    await desk.send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 })
    if (item === 'Rename…') await desk.shot('passkey-menu')
    await desk.press(item)
  }
  check('it is named after the browser and the system', / on (Mac|Linux|Windows)$/.test(row), row)
  await menu('Rename…')
  await desk.fill('#passkey-name', 'Work laptop')
  await desk.press('Rename')
  await desk.says('Work laptop')
  check('a passkey can be renamed', sql(`SELECT name FROM passkeys WHERE name='Work laptop'`) === 'Work laptop')
  await menu('Remove…')
  await desk.says('Remove Work laptop?')
  await desk.shot('remove')
  // This browser has none: the password is under the button.
  await desk.press('Use Password Instead')
  await desk.fill('#identity-password', PASSWORD)
  await desk.press('Remove')
  await until('the row without one', () => desk.has('Add a Passkey')).catch(async (err) => {
    throw new Error(`${err.message}; the page: ${await desk.text()}`)
  })
  check('removing it signs out the browser that came in with it, and not this one', (await page.who()) === null && (await desk.who()) === OWNER)

  // The device still has it.
  await page.go(`${HERE}/login`)
  await page.answers(false)
  if (!(await page.credentials()).length) await page.send('WebAuthn.addCredential', { authenticatorId: page.auth, credential: copy })
  await page.waitSuggesting()
  await page.answers(true)
  await page.press('Use a Passkey')
  await page.told('This passkey was removed: sign in with your password.')
  await sleep(1500)
  check('a device that answers by itself is not asked over and over', (await page.run('window.asked.length')) <= 4, await page.run('[window.asked, window.told]'))
  check('a removed passkey does not sign in', (await page.who()) === null)
  await page.shot('sign-in-removed')
  await page.answers(false)
  const forgotten = await page.run('window.forgotten')
  check('and the browser is told to forget it', forgotten[0]?.rpId === 'localhost' && Buffer.from(forgotten[0].credentialId, 'base64url').equals(Buffer.from(key.credentialId, 'base64')), forgotten)

  // One from an address the dashboard no longer has.
  sql(`INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags) SELECT gen_random_uuid(), id, '\\x01', '\\x01', 'servera.old.example.com', '1Password', 0 FROM users WHERE email='${OWNER}'`)
  sql(`INSERT INTO passkeys (id,user_id,credential_id,public_key,host,name,flags,last_used_at) SELECT gen_random_uuid(), id, '\\x02', '\\x01', 'localhost', 'iCloud Keychain', 0, now() - interval '3 hours' FROM users WHERE email='${OWNER}'`)
  await desk.go(`${HERE}/settings/you`)
  await desk.says('1 of 2 work here')
  await desk.press('Passkeys')
  await desk.says('Made at servera.old.example.com. It does not work here.')
  check('one from an old address is listed as what it is', true)
  await desk.shot('you-old-address')
  await desk.shot('you-old-address-phone', { width: 390, height: 844, dark: true })

  // Servera starts anew between the password and the finger.
  sql(`DELETE FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await desk.go(`${HERE}/settings/you`)
  await desk.press('Add a Passkey')
  await desk.fill('#identity-password', PASSWORD)
  await desk.answers(true)
  await desk.hold('create')
  await desk.press('Continue')
  await until('the question', () => desk.run('!!window.touch'))
  await restart()
  await desk.run('window.touch()')
  await desk.says('The passkey was not added')
  await sleep(500)
  check('what Servera did not keep, the device does not keep either', (await desk.credentials()).length === 0, await desk.credentials())
  await desk.shot('add-refused')
  await desk.press('Continue')
  await until('the question', () => desk.run('!!window.touch'))
  await sleep(300)
  await desk.run('window.touch()')
  await desk.says('Not used yet')
  check('and going on from there adds it', (await desk.credentials()).length === 1)

  await confirming(desk)
  await appConfirms(await Page.open(chrome), (await desk.credentials())[0])

  // A new password ends the other browsers, and says that the passkeys are not among them.
  await desk.press('Password')
  await desk.says('Passkeys keep working')
  check('changing the password says that the passkeys stay', true)
  await desk.shot('password-dialog')

  // An account of an identity provider has no passkeys, and Search does not lead to them.
  const search = async () => {
    await desk.go(`${HERE}/settings/you`)
    await desk.says('Agents and Tokens')
    await desk.send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'k', code: 'KeyK', windowsVirtualKeyCode: 75, modifiers: 4 })
    await until('Search', () => desk.run(`document.activeElement?.tagName === 'INPUT'`))
    await desk.send('Input.insertText', { text: 'passkey' })
    await sleep(700)
    return desk.run(`[...document.querySelectorAll('[role=option]')].some((o) => o.innerText.startsWith('Passkeys'))`)
  }
  const found = await search()
  sql(`CREATE TABLE kept AS SELECT id, password_hash FROM users; UPDATE users SET password_hash='' WHERE email='${OWNER}'; DELETE FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  const foundWithout = await search()
  check('Search finds the passkeys where the account can have some, and only there', found && !foundWithout, [found, foundWithout])
  sql(`UPDATE users u SET password_hash=k.password_hash FROM kept k WHERE k.id=u.id`)

  // How it reads in the Activity Log.
  await desk.go(`${HERE}/settings/activity`)
  await desk.says('signed in with a passkey')
  const log = await desk.text()
  check('the Activity Log has all of it', log.includes('added the passkey') && log.includes(`renamed the passkey ${row.replace('More for ', '')} to Work laptop`) && log.includes('removed the passkey Work laptop'), log)
  await desk.shot('activity')

  // The server's own command opens the account again without any passkey.
  const env = { ...process.env, SERVERA_DATABASE_URL: databaseURL(), SERVERA_SECRET_KEY: secret }
  const said = execFileSync(join(dir, 'servera-server'), ['account', 'reset-two-step', MEMBER], { env, encoding: 'utf8' })
  check('the command on the server removes the passkeys and says so', said.includes('passkeys are removed') && sql(`SELECT count(*) FROM passkeys k JOIN users u ON u.id=k.user_id WHERE u.email='${MEMBER}'`) === '0' && (await other.who()) === null, said)
}

/** What confirms a risky step in the dashboard (ADR 0130). */
async function confirming(desk) {
  await restart()
  const posts = (path) => desk.posts.filter((p) => p.path.endsWith(path))
  const fields = () => desk.run(`!!document.querySelector('[role=dialog] #identity-password, [role=alertdialog] #identity-password')`)
  const dialog = (open) => until(open ? 'the dialog' : 'the page without a dialog', async () => (await desk.run(`!!document.querySelector('[role=dialog], [role=alertdialog]')`)) === open)
  const twoStep = (on) => sql(`UPDATE users SET totp_enabled_at=${on ? 'now()' : 'NULL'} WHERE email='${OWNER}'`)
  const add = async () => {
    await desk.go(`${HERE}/settings/you`)
    await desk.answers(true)
    await desk.press('Add a Passkey')
    await desk.fill('#identity-password', PASSWORD)
    await desk.press('Continue')
    await desk.says('Not used yet')
  }
  sql(`DELETE FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await desk.authenticator()

  // The page is told of a newer release. The server knows of none: it says so to whoever confirmed.
  const { identifier } = await desk.send('Page.addScriptToEvaluateOnNewDocument', {
    source: `{
      const send = window.fetch.bind(window)
      const release = { version: 'v0.2.0', url: 'https://example.com', notes: '', publishedAt: '2026-12-20T00:00:00Z', security: false }
      const more = {
        '/api/v1/system/version': { current: 'v0.1.0', checkEnabled: true, updateAvailable: true, latest: release, behind: [release] },
        '/api/v1/system/upgrade': { available: true, reason: '' },
      }
      window.fetch = async (to, o) => {
        const r = await send(to, o)
        const add = (o?.method ?? 'GET') === 'GET' && more[new URL(to, location.href).pathname]
        return add && r.ok ? new Response(JSON.stringify({ ...(await r.json()), ...add }), { status: 200, headers: r.headers }) : r
      }
    }`,
  })
  const update = async () => {
    await desk.go(`${HERE}/settings/updates`)
    await desk.press('Update')
    await dialog(true)
    await sleep(300)
  }
  await update()
  check('without a passkey the update asks for the password', (await fields()) && !(await desk.has('Use Password Instead')))
  await desk.shot('update-no-passkey')
  await add()
  await update()
  check('with one it asks for nothing', !(await fields()) && (await desk.has('Use Password Instead')))
  await desk.views('update')
  await desk.press('Use Password Instead')
  await until('the fields', fields)
  check('the password is one press away and has the keyboard', (await desk.run('document.activeElement?.id')) === 'identity-password' && (await desk.has('Use a Passkey')))
  await sleep(300)
  await desk.views('update-password')
  await desk.press('Use a Passkey')
  await until('no fields', async () => !(await fields()))

  // The person closes the browser's question, and then gives a finger.
  await desk.run(`(() => { const ask = navigator.credentials.get; navigator.credentials.get = async () => { navigator.credentials.get = ask; window.closed1 = true; throw new DOMException('', 'NotAllowedError') } })()`)
  await desk.press('Update')
  await until('the question', () => desk.run('window.closed1'))
  await sleep(400)
  check('closing the browser’s question leaves the dialog as it was', posts('/system/upgrade').length === 0 && (await desk.run(`!document.querySelector('[role=alert]')`)) && !(await fields()))
  await desk.press('Update')
  await until('an answer', () => desk.run(`!!document.querySelector('[role=alert]')`))
  const sent = JSON.parse(posts('/system/upgrade').at(-1).body)
  const why = await desk.run(`document.querySelector('[role=alert]').innerText`)
  check('the button asks for the passkey and goes on by itself', sent.version === 'v0.2.0' && !!sent.passkey?.response?.signature && !('password' in sent) && !('code' in sent), sent)
  check('the server takes it: all that is left is that it has nothing to update to', !/password|passkey|too long/i.test(why), why)
  const again = await desk.api('POST', '/system/upgrade', sent)
  check('the same answer confirms nothing more', again.status === 422 && again.text.includes('took too long'), again)
  await desk.press('Cancel')
  await dialog(false)

  // With the keyboard alone, and with a question that waits when the person changes their mind.
  await update()
  await desk.hold('get')
  const waits = () => until('the question', () => desk.run('!!window.touch'))
  const touch = () => desk.run('(() => { const t = window.touch; window.touch = undefined; t() })()')
  const n = posts('/system/upgrade').length
  await desk.tabTo('Update')
  await desk.key('Enter')
  await waits()
  await desk.run(`(() => { const ask = navigator.credentials.get; navigator.credentials.get = async () => { navigator.credentials.get = ask; await new Promise((r) => setTimeout(r, 400)); throw new DOMException('', 'NotAllowedError') } })()`)
  await desk.tabTo('Use Password Instead')
  await desk.key('Enter')
  await until('the fields', fields)
  check('changing over while the question waits', (await desk.at()) === 'identity-password' && posts('/system/upgrade').length === n, await desk.at())
  await touch()
  await sleep(300)
  check('an answer that comes after it does nothing', posts('/system/upgrade').length === n && (await fields()))
  await desk.key('Tab')
  await desk.tabTo('Use a Passkey')
  await desk.key('Enter')
  await until('no fields', async () => !(await fields()))
  check('and back, with the keyboard where it was', (await desk.at()) === 'Use Password Instead', await desk.at())
  await desk.tabTo('Update')
  await desk.key('Enter')
  await sleep(900)
  check('after the question was closed the button still has the keyboard', (await desk.at()) === 'Update', await desk.at())
  await desk.tabTo('Update')
  await desk.key('Enter')
  await waits()
  await desk.key('Escape')
  await dialog(false)
  await touch()
  await sleep(300)
  check('closing the dialog takes the question back', posts('/system/upgrade').length === n)
  await desk.go(`${HERE}/settings/updates`)
  await desk.press('Update automatically')
  await dialog(true)
  await sleep(300)
  await desk.views('update-window')
  await desk.press('Turn On')
  await dialog(false)
  check('a window for updates is kept', sql(`SELECT count(*) FROM settings WHERE value::text LIKE '%startHour%'`) === '1')
  await desk.send('Page.removeScriptToEvaluateOnNewDocument', { identifier })

  // From here on the password would need a code as well.
  twoStep(true)
  await desk.go(`${HERE}/settings/you`)
  await desk.press('Two-step sign-in')
  await dialog(true)
  await sleep(300)
  check('turning two-step sign-in off takes the password all the same', (await fields()) && !(await desk.has('Use Password Instead')) && !(await desk.has('Use a Passkey')))
  await desk.views('two-step-off')
  await desk.press('Cancel')
  await dialog(false)

  // The ways into the account.
  for (const name of ['Password', 'Email']) {
    // The row says its value too.
    await desk.press(await desk.run(`[...document.querySelectorAll('button')].map((b) => b.innerText.trim()).find((t) => t.startsWith('${name}'))`))
    await dialog(true)
    check(`${name}: the password all the same`, (await desk.run(`!!document.querySelector('[role=dialog] input[type=password]')`)) && !(await desk.has('Use Password Instead')))
    await desk.press('Cancel')
    await dialog(false)
  }

  // Refused: the number of its uses went backwards.
  await desk.go(`${HERE}/settings/administrators`)
  await desk.press('Add Administrator…')
  await dialog(true)
  await sleep(300)
  await desk.views('administrator')
  sql(`UPDATE passkeys SET sign_count=100000 WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await desk.press('Add')
  await desk.told('copied')
  check('one that is refused says why, with the password beside it', !(await fields()) && (await desk.has('Use Password Instead')))
  await desk.views('confirm-refused')
  sql(`UPDATE passkeys SET sign_count=0 WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await desk.press('Add')
  await dialog(false)
  check('and the next press asks again', sql(`SELECT admin FROM users WHERE email='${MEMBER}'`) === 't')
  sql(`UPDATE users SET admin=false WHERE email='${MEMBER}'`)

  // Removed elsewhere while the dialog stands here.
  await desk.go(`${HERE}/settings/administrators`)
  const before = posts('/me/passkey/options').length
  await desk.press('Add Administrator…')
  await until('the challenge', async () => posts('/me/passkey/options').length > before)
  await sleep(300)
  sql(`DELETE FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await desk.press('Add')
  await until('the fields', fields)
  check('a removed one says so, and the password is asked for', (await desk.text()).includes('This passkey was removed') && !(await desk.has('Use a Passkey')) && (await desk.run('window.forgotten.length')) === 1, await desk.text())
  await desk.views('confirm-removed')
  await desk.press('Cancel')
  await dialog(false)
  twoStep(false)
  await desk.authenticator()
  await add()

  // It confirms its own end.
  await desk.run(`document.querySelector('.animate-expand button[aria-label^="More for"]').focus()`)
  await desk.key('Enter')
  await desk.press('Remove…')
  await dialog(true)
  await sleep(300)
  check('removing a passkey asks for one', !(await fields()) && (await desk.has('Use Password Instead')))
  await desk.views('remove-passkey')
  await desk.press('Remove')
  await dialog(false)
  check('and it can be itself', sql(`SELECT count(*) FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`) === '0')
  await desk.go(`${HERE}/settings/administrators`)
  await desk.press('Add Administrator…')
  await dialog(true)
  check('then the password is asked for again', (await fields()) && !(await desk.has('Use a Passkey')))
  await desk.authenticator()
  await add()
  await addresses(desk)
}

/**
 * The dialogs of the addresses. The page is told of a move and of old addresses that are not there. What it sends
 * goes to the server as a window for updates, which is confirmed the same way: so the passkey is really checked.
 */
async function addresses(desk) {
  const { identifier } = await desk.send('Page.addScriptToEvaluateOnNewDocument', {
    source: `{
      const send = window.fetch.bind(window)
      const now = '2026-12-25T00:00:00Z'
      const state = { panel: 'servera.example.com', base: 'apps.example.com', panelUrl: 'https://servera.example.com', free: false, fixed: false, tunnel: false, signInProviders: 0, passkeys: 1, todo: [] }
      const json = (v) => new Response(JSON.stringify(v), { status: 200, headers: { 'Content-Type': 'application/json' } })
      window.confirmedWith = []
      window.fetch = async (to, o) => {
        const path = new URL(to, location.href).pathname
        if (path === '/api/v1/settings/domains') return json({ ...state, ...(location.search.includes('old') || sessionStorage.old ? { previous: { panel: 'servera.example.com', base: 'old.example.com', movedAt: now } }
          : { move: { id: 'a', origin: 'dashboard', panel: 'servera.example.com', base: 'new.example.com', startedAt: now, proven: true, provenAt: now, checks: [], records: [], renames: 3 } }) })
        if (/domains[/](move[/]commit|move-back|retire)$/.test(path)) {
          const { passkey, password, code } = JSON.parse(o.body)
          const r = await send('/api/v1/system/upgrade/auto', { ...o, method: 'PUT', body: JSON.stringify({ window: { startHour: 1, endHour: 4 }, passkey, password, code }) })
          window.confirmedWith.push([path.split('/').pop(), !!passkey, r.status])
          return r.ok ? json(state) : r
        }
        const r = await send(to, o)
        return path === '/api/v1/me' && r.ok ? json({ ...(await r.json()), door: 'open' }) : r
      }
    }`,
  })
  const dialog = (open) => until(open ? 'the dialog' : 'the page without a dialog', async () => (await desk.run(`!!document.querySelector('[role=dialog]')`)) === open)
  /** A row by what it begins with: it says its value too. */
  const row = async (name) => {
    let whole
    await until(`the row "${name}"`, async () => (whole = await desk.run(`[...document.querySelectorAll('button')].map((b) => b.getAttribute('aria-label') ?? b.innerText.trim()).find((t) => t.startsWith('${name}'))`)))
    await desk.press(whole)
  }
  const done = (what) => until(what, async () => (await desk.run('window.confirmedWith')).some(([step, passkey, status]) => step === what && passkey && status === 204))
  const plain = () => desk.run(`!document.querySelector('[role=dialog] #identity-password')`)
  await desk.answers(true)
  await desk.go(`${HERE}/settings/domains`)
  await row('New services')
  await dialog(true)
  await sleep(300)
  check('moving an address asks for no password', (await plain()) && (await desk.has('Use Password Instead')))
  await desk.views('move-address')
  await desk.press('Move')
  await done('commit')
  await dialog(false)
  await desk.run(`sessionStorage.old = '1'`)
  await desk.go(`${HERE}/settings/domains`)
  await row('Old addresses')
  await desk.press('Move Back…')
  await desk.says('Move Back to')
  await sleep(400)
  await desk.views('move-back')
  await desk.press('Move Back')
  await done('move-back')
  await dialog(false)
  await desk.go(`${HERE}/settings/domains`)
  await row('Old addresses')
  await desk.press('Retire…')
  await until('the name', () => desk.run(`!!document.querySelector('#domains-typed')`))
  await sleep(400)
  const asked = await desk.run('window.asked.length')
  await desk.press('Retire')
  await desk.says('Type the name')
  check('nor does the browser ask before the name is typed', (await desk.run('window.asked.length')) === asked)
  await desk.fill('#domains-typed', 'servera.example.com')
  await desk.views('retire')
  await desk.press('Retire')
  await done('retire')
  await dialog(false)
  check('a passkey moves the addresses, moves them back and retires them', true)
  await desk.run('delete sessionStorage.old')
  await desk.send('Page.removeScriptToEvaluateOnNewDocument', { identifier })
  await desk.go(`${HERE}/settings/you`)
}

/** What a paired app does, and the page it opens. */
async function appConfirms(page, credential) {
  await restart()
  const token = `srv_${randomBytes(24).toString('base64url')}`
  sql(`INSERT INTO api_tokens (id,user_id,name,token_hash,prefix,kind) SELECT gen_random_uuid(), id, 'Ada’s iPhone', decode('${createHash('sha256').update(token).digest('hex')}','hex'), '${token.slice(0, 8)}', 'device' FROM users WHERE email='${OWNER}'`)
  const app = async (method, path, body) => {
    const r = await fetch(`${HERE}/api/v1${path}`, { method, headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) })
    const text = await r.text()
    return { status: r.status, body: text ? JSON.parse(text) : undefined }
  }
  const step = () => app('PUT', '/system/upgrade/auto', { window: { startHour: 3, endHour: 5 } })
  const begin = async () => {
    const verifier = randomBytes(32).toString('base64url')
    return { verifier, ...(await app('POST', '/me/confirm/browser', { challenge: createHash('sha256').update(verifier).digest('base64url') })).body }
  }
  check('an app is told that a passkey confirms', (await app('GET', '/me')).body.user.confirmsWithPasskey === true)
  const refused = await step()
  check('and has to confirm before a risky step', refused.status === 403 && refused.body.code === 'confirm_identity', refused)

  // The page never sees the app's own address: this computer may have the app, and would open it. It is sent to one
  // that leaves it where it is.
  const replies = []
  let left = 0
  page.on('Fetch.requestPaused', async ({ requestId, request, responseStatusCode }) => {
    if (request.url.endsWith('/back-to-the-app')) {
      left++
      return page.send('Fetch.fulfillRequest', { requestId, responseCode: 204 })
    }
    if (responseStatusCode !== 200) return page.send('Fetch.continueRequest', { requestId })
    const { body } = await page.send('Fetch.getResponseBody', { requestId })
    replies.push(JSON.parse(Buffer.from(body, 'base64')))
    return page.send('Fetch.fulfillRequest', { requestId, responseCode: 200, responseHeaders: [{ name: 'Content-Type', value: 'application/json' }], body: Buffer.from(JSON.stringify({ redirect: `${HERE}/back-to-the-app` })).toString('base64') })
  })
  await page.send('Fetch.enable', { patterns: [{ urlPattern: '*/api/v1/auth/confirm', requestStage: 'Response' }, { urlPattern: '*/back-to-the-app' }] })
  await page.send('WebAuthn.addCredential', { authenticatorId: page.auth, credential })

  const first = await begin()
  await page.go(first.url)
  await page.says('Confirm It Is You')
  check('the page needs no session and says which app asks', (await page.who()) === null && (await page.text()).includes('Ada’s iPhone'), await page.text())
  check('it asks for nothing by itself', (await page.run('window.asked.length')) === 0)
  await page.views('confirm')
  await page.verifies(false)
  await page.answers(true)
  await page.press('Use a Passkey')
  await sleep(1000)
  check('a device that cannot verify its user confirms nothing', replies.length === 0 && (await page.has('Use a Passkey')), await page.text())
  await page.verifies(true)
  sql(`UPDATE passkeys SET sign_count=100000 WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await page.press('Use a Passkey')
  await page.told('copied')
  await page.views('confirm-trouble')
  sql(`UPDATE passkeys SET sign_count=0 WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await page.press('Use a Passkey')
  await page.says('Go on in the app.')
  const back = new URL(replies[0].redirect)
  check('it goes back to the app with a code', back.protocol === 'servera:' && back.host === 'confirmed' && !!back.searchParams.get('code') && left === 1, replies)
  await page.press('Open Servera')
  await until('the app again', async () => left === 2)
  check('and once more by hand, where the browser did not', left === 2)
  await page.views('confirmed')
  const until10 = await app('POST', '/me/confirm', { browserCode: back.searchParams.get('code'), verifier: first.verifier })
  check('the app takes the code, and has ten minutes', until10.status === 200 && new Date(until10.body.until) - Date.now() > 9 * 60_000, until10)
  check('in which the step needs nothing more', (await step()).status === 204)

  await page.go('about:blank').catch(() => {})
  await page.go(first.url)
  await page.says('This Request Is Over')
  check('a used request says so', !(await page.has('Use a Passkey')))
  await page.views('confirm-over')
  // Its passkeys went while the app was on its way.
  const second = await begin()
  sql(`CREATE TABLE away AS SELECT * FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}'); DELETE FROM passkeys WHERE user_id=(SELECT id FROM users WHERE email='${OWNER}')`)
  await page.go('about:blank').catch(() => {})
  await page.go(second.url)
  await page.says('No Passkey Here')
  check('without a passkey the page leads back to the password', (await page.text()).includes('Use your password in the app.'))
  await page.shot('confirm-none')
  sql(`INSERT INTO passkeys SELECT * FROM away; DROP TABLE away`)
}

try {
  await main()
} catch (err) {
  failures.push(err.message)
  console.log(`FAIL  ${err.stack}`)
}
for (const c of cleanups.reverse()) await Promise.resolve().then(c).catch((err) => console.log(`cleanup: ${err.message}`))
rmSync(dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
console.log(`\n${passed} passed, ${failures.length} failed`)
process.exit(failures.length ? 1 : 0)

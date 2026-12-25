// The smallest extension that does something: it asks what is new, and says what is on its page.
import { setTimeout as sleep } from 'node:timers/promises'

const { SERVERA_EXTENSION_URL: url, SERVERA_EXTENSION_TOKEN: token, LAMP_NAME: lamp = 'Night lamp' } = process.env
let on = true

async function call(method, path, body) {
  const answer = await fetch(url + path, {
    method,
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: body && JSON.stringify(body),
    signal: AbortSignal.timeout(75_000), // longer than the longest wait
  })
  if (answer.ok) return answer.status === 204 ? undefined : answer.json()
  const { error } = await answer.json().catch(() => ({ error: { message: answer.statusText } }))
  throw Object.assign(new Error(`${method} ${path}: ${error.path ?? ''} ${error.message}`), { wait: Number(answer.headers.get('Retry-After')) || 5 })
}

/** What is on its first page. It says what things mean, and Servera draws them. */
function home(services) {
  const down = services.filter((s) => s.state === 'down')
  return {
    state: down.length > 0 ? { is: 'broken', text: `${down.length} down` } : { is: 'fine', text: 'All is well' },
    main: 'switch',
    blocks: [
      { id: 'lamp', kind: 'figures', items: [{ label: lamp, value: !on ? 'Off' : down.length > 0 ? 'Red' : 'Green' }, { label: 'Services', value: { count: services.length } }] },
      { id: 'down', kind: 'rows', title: 'Down', empty: 'None', rows: down.slice(0, 100).map((s) => ({ id: `${s.id}.${s.environment.id}`, title: { service: s.id }, state: 'broken', note: s.environment.name, opens: { service: s.id } })) },
    ],
    actions: { switch: { label: on ? 'Turn Lamp Off' : 'Turn Lamp On' } },
  }
}

/** Everything as it is now, sent again. What did not change changes nothing. */
async function look() {
  const services = await call('GET', '/services')
  await call('PUT', '/pages/home', home(services))
  const down = services.filter((s) => s.state === 'down')
  if (down.length > 0) await call('PUT', '/needs/down', { rank: 'broken', title: `${lamp} is red`, detail: `${down[0].name.slice(0, 60)} is down` })
  else await call('DELETE', '/needs/down')
}

for (let after = ''; ; ) {
  try {
    const next = await call('POST', '/next', { after, wait: 50 }) // also its sign of life
    if (next.leaving) {
      // Here goes what takes back what it made elsewhere.
      await call('POST', '/left')
      break
    }
    for (const press of next.presses) { // first: each is handed out once
      on = !on
      await call('POST', `/presses/${press.id}`, { result: 'done', say: on ? 'The lamp is on' : 'The lamp is off', pages: { home: home(await call('GET', '/services')) } })
    }
    if (next.changed.length > 0) await look()
    after = next.cursor
  } catch (e) {
    console.error(e.message)
    await sleep((e.wait ?? 5) * 1000)
    after = '' // an unknown place is answered with everything
  }
}

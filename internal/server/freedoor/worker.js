// Hands every request to the edge of a Servera installation, through its tunnel (ADR 0113). It is
// called by the Pages project that has the addresses, never from outside.
export default {
  async fetch(req, env) {
    const url = new URL(req.url)
    const headers = new Headers(req.headers)
    // Who the visitor is, as Cloudflare says, whatever the request claims.
    const visitor = req.headers.get('cf-connecting-ip') || ''
    headers.set('cf-connecting-ip', visitor)
    headers.set('x-forwarded-for', visitor)
    headers.set('x-real-ip', visitor)
    headers.set('x-forwarded-proto', 'https')
    try {
      return await env.EDGE.fetch('http://' + url.host + url.pathname + url.search, {
        method: req.method,
        headers,
        body: req.body,
        redirect: 'manual',
      })
    } catch {
      return new Response(away, {
        status: 523,
        headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', 'retry-after': '30' },
      })
    }
  },
}

const away = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>Not connected right now</title>
<style>
  :root { color-scheme: light dark }
  body { margin: 0; min-height: 100vh; display: grid; place-content: center; text-align: center; font: 16px/1.5 system-ui, sans-serif; padding: 24px }
  h1 { font-size: 22px; font-weight: 600; margin: 0 0 6px }
  p { margin: 0; opacity: .65 }
</style>
<h1>Not connected right now</h1>
<p>The computer that serves this page is off or offline. Try again later.</p>
</html>
`

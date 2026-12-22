import { createServer } from 'node:http'
import { hello } from '@studio/words'

createServer(async (req, res) => {
  const api = await fetch(process.env.API_URL).then((r) => r.text(), (e) => String(e))
  res.end(`${hello('the site')}. ${api}`)
}).listen(process.env.PORT)

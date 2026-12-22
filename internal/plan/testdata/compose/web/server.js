const net = require('node:net')
const http = require('node:http')

const { hostname, port, password } = new URL(process.env.REDIS_URL)
const ask = () =>
  new Promise((done) => {
    const c = net.connect(Number(port), hostname, () => c.write(`${password ? `AUTH ${password}\r\n` : ''}PING\r\n`))
    c.on('data', (d) => String(d).includes('PONG') && (c.end(), done('the cache answers')))
    c.on('error', (e) => done(e.message))
  })
http.createServer(async (q, r) => r.end(`${process.env.GREETING} from Compose, ${await ask()}`)).listen(8080)

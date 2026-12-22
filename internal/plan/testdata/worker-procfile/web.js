require('node:http').createServer((q, r) => r.end('Hello from a Procfile')).listen(process.env.PORT)

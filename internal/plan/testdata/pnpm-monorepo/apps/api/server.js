import { createServer } from 'node:http'
import { hello } from '@studio/words'

if (!process.env.API_SECRET) throw new Error('API_SECRET is not set')
createServer((req, res) => res.end(hello('the API'))).listen(process.env.PORT)

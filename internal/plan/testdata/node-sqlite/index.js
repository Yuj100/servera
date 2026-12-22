import { createServer } from 'node:http'
import { DatabaseSync } from 'node:sqlite'

const db = new DatabaseSync(process.env.DATABASE_PATH)
db.exec('create table if not exists visits (at text)')

createServer((req, res) => {
  db.prepare('insert into visits values (?)').run(new Date().toISOString())
  const { n } = db.prepare('select count(*) as n from visits').get()
  res.end(`Hello from SQLite, visit ${n}`)
}).listen(process.env.PORT)

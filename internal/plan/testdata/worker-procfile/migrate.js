const { Client } = require('pg')

const c = new Client(process.env.DATABASE_URL)
c.connect()
  .then(() => c.query('create table if not exists jobs (id serial)'))
  .then(() => c.end())

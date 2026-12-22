import { describe, expect, it } from 'vitest'
import { addressProblem, reasonOf, restoreFailure } from './reasons'

// As the tools print them.
const REFUSED = 'pg_dump: error: connection to server at "db.example.com" (203.0.113.7), port 5432 failed: Connection refused Is the server running on that host and accepting TCP/IP connections?'

describe('why a backup failed', () => {
  it('is said in words where the tool’s own are known', () => {
    const full = 'The server’s disk is full. Make room on it, then try again.'
    expect(reasonOf('dump exited with code 1: pg_dump: error: could not write to file: No space left on device')).toBe(full)
    expect(reasonOf('write /var/lib/servera-agent/backups/x.partial: no space left on device')).toBe(full)
    expect(reasonOf('dump exited with code 1: pg_dump: error: connection to server at "127.0.0.1", port 5432 failed: FATAL:  the database system is in recovery mode')).toBe('The database had crashed and was recovering.')
    expect(reasonOf('dump exited with code 1: AUTH failed: WRONGPASS invalid username-password pair or user is disabled.')).toMatch(/^The database refuses the password in its variables/)
    expect(reasonOf('restore failed: exit 1: pg_restore: error: could not execute query: ERROR:  extension "vector" is not available')).toBe('The extension vector is missing in the database’s image.')
    expect(reasonOf('dump exited with code 137: ')).toBe('It was stopped from outside, most likely for lack of memory.')
  })
  it('stays as it was written otherwise, without how the tool was called', () => {
    expect(reasonOf('dump exited with code 1: pg_dump: error: could not receive data from WAL stream')).toBe('Could not receive data from WAL stream')
    expect(reasonOf('dump exited with code 1: ')).toBe('The server gave no reason.')
    expect(reasonOf('node1 keeps this backup and is offline')).toBe('node1 keeps this backup and is offline')
  })
  it('gives what a storage answered without the names of its files', () => {
    const damaged = "the backup's file on this server is damaged, and its copy elsewhere could not be read: s3 get backups/e/s/20261222T054508Z.dump.age: "
    expect(reasonOf(damaged + '507 Insufficient Storage')).toBe('The backup’s file on this server is damaged, and its copy elsewhere could not be read: 507 Insufficient Storage')
    expect(reasonOf("replay the binary log: binlog.000006: the backup's file is not on this server, and its copy elsewhere could not be read: decrypt b/e/s/binlog.000006.age: Please reduce your request rate.")).toBe(
      'A file of the log is not on this server, and its copy elsewhere could not be read: the storage is too busy right now.',
    )
  })
})

describe('why an import failed', () => {
  const says = (error: string) => restoreFailure('import', error).reason
  it('names the other database, which was never read: nothing here changed', () => {
    expect(restoreFailure('import', REFUSED)).toEqual({ reason: 'The other database refuses the connection. Check its address and its port.', unchanged: true })
    expect(says('pg_dump: error: could not translate host name "no-such.test" to address: Name or service not known')).toBe('There is no server named no-such.test.')
    expect(says("ERROR 2005 (HY000): Unknown MySQL server host 'no-such.test' (-2)")).toBe('There is no server named no-such.test.')
    expect(says("can't create session: failed to connect to mongodb://h/: server selection error: context deadline exceeded, Last error: dial tcp: lookup no-such.test on 127.0.0.11:53: no such host")).toBe('There is no server named no-such.test.')
    expect(says('Could not connect to Valkey at no-such.test:6379: Name does not resolve')).toBe('There is no server named no-such.test.')
    expect(says("ERROR 2003 (HY000): Can't connect to MySQL server on 'h:1' (111)")).toMatch(/refuses the connection/)
    expect(says("ERROR 2003 (HY000): Can't connect to MySQL server on 'h:1' (110)")).toMatch(/does not answer/)
    expect(says("nothing was changed: ERROR 1045 (28000): Access denied for user 'a'@'10.0.0.1' (using password: YES)")).toBe('The other database refuses this user or password.')
    expect(says('pg_dump: error: connection to server at "h" (1.2.3.4), port 5432 failed: FATAL:  database "shop" does not exist')).toBe('There is no database named shop there.')
    expect(says('pg_dump: error: aborting because of server version mismatch pg_dump: detail: server version: 18.1 (Debian 18.1-1.pgdg13+1); pg_dump version: 17.6')).toBe('The other database is PostgreSQL 18, this one 17. It can only be copied into one that is as new.')
  })
  it('does not say so once this side was reached', () => {
    expect(restoreFailure('import', 'ERROR:  could not extend file "base/1": No space left on device')).toEqual({ reason: 'The server’s disk is full. Make room on it, then try again.', unchanged: false })
    expect(restoreFailure('import', 'psql: error: connection to server at "127.0.0.1", port 5432 failed: Connection refused')).toEqual({ reason: 'The database did not answer.', unchanged: false })
  })
  it('says that the backup made first is what failed', () => {
    const failed = { reason: 'What it holds now could not be backed up first. The server’s disk is full. Make room on it, then try again.', unchanged: true }
    expect(restoreFailure('import', 'safety backup failed, nothing was copied: write x: no space left on device')).toEqual(failed)
    expect(restoreFailure('backup', 'safety backup before restore failed, restore aborted: write x: no space left on device')).toEqual(failed)
  })
})

describe('the address to import from', () => {
  it('is checked for what can be seen in it', () => {
    expect(addressProblem('postgres://u:p%40@db.example.com:5432/shop?sslmode=require', 'postgres')).toBeUndefined()
    expect(addressProblem('mongodb+srv://u:p@cluster0.example.net', 'mongo')).toBeUndefined()
    expect(addressProblem('redis://:p@[2001:db8::1]:6379', 'redis')).toBeUndefined()
    for (const address of ['hello', 'db.example.com:5432', 'mysql://u:p@h/x', 'https://h']) expect(addressProblem(address, 'postgres')).toBe('It begins with postgresql://')
    expect(addressProblem('postgresql://u:p@:5432/x', 'postgres')).toBe('It names no server')
    expect(addressProblem('postgresql://u:p@localhost:5432/x', 'postgres')).toMatch(/^localhost is this database itself/)
    expect(addressProblem('postgresql://u:p@postgres.railway.internal:5432/railway', 'postgres', 'DATABASE_PUBLIC_URL')).toBe('postgres.railway.internal only works inside Railway: use DATABASE_PUBLIC_URL')
  })
})

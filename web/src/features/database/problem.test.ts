import { expect, test } from 'vitest'
import { readProblem } from './problem'

const at = (message: string, source: string) => {
  const p = readProblem(message, source)
  return p.at && source.slice(p.at.from, p.at.to)
}

test('reads what PostgreSQL says, and finds the word in the line it names', () => {
  const source = 'select 1;\n\nselect id,\n  nme\nfrom users'
  const message = 'column "nme" does not exist\nLINE 2:   nme\nHINT:  Perhaps you meant to reference the column "users.name".'
  expect(readProblem(message, source)).toEqual({
    text: 'Column "nme" does not exist',
    more: 'Perhaps you meant to reference the column "users.name".',
    at: { from: 24, to: 27 },
  })
  expect(at('syntax error at or near "and"\nLINE 2:   and 1;', "select * from users where a = 'and' and\n  and 1")).toBe('and')
  expect(readProblem('syntax error at or near "and"\nLINE 2:   and 1;', 'where x and\n  and 1').at).toEqual({ from: 14, to: 17 })
})

test('keeps the row a constraint names apart from the message', () => {
  expect(readProblem('update or delete on table "orders" violates foreign key constraint "x"\nDETAIL:  Key (id)=(9) is still referenced from table "order_items".')).toEqual({
    text: 'Update or delete on table "orders" violates foreign key constraint "x"',
    more: 'Key (id)=(9) is still referenced from table "order_items".',
    at: undefined,
  })
})

test('finds the name MySQL does not know, and where its syntax stopped', () => {
  expect(at("Unknown column 'nme' in 'field list'", 'select id,\n nme from accounts')).toBe('nme')
  expect(at("Table 'app.acounts' doesn't exist", 'select * from acounts')).toBe('acounts')
  const syntax = "You have an error in your SQL syntax; check the manual that corresponds to your MySQL server version for the right syntax to use near 'form accounts' at line 1"
  expect(readProblem(syntax, 'select * form accounts').text).toBe("Syntax error near 'form accounts' at line 1")
  expect(at(syntax, 'select * form accounts')).toBe('form accounts')
})

test('finds the letter mongosh stopped at', () => {
  expect(at('This is not a mongosh expression: Unexpected token (2:20)', 'db.articles.find({a:)')).toBe(')')
})

test('tells a change from a slip of the hand', () => {
  expect(readProblem('DELETE cannot run read-only: turn on Allow Writes to run it', 'delete from users')).toEqual({ text: 'DELETE cannot run read-only', writes: true })
  expect(readProblem('cannot execute nextval() in a read-only transaction\nThis query changes data: turn on Allow Writes to run it.')).toEqual({ text: 'This query changes data', writes: true })
  expect(readProblem('SELCT cannot run read-only: turn on Allow Writes to run it', 'select 1;\nselct 2')).toEqual({ text: 'There is no statement SELCT', at: { from: 10, to: 15 } })
  expect(readProblem('the function pg_read_file cannot run read-only: turn on Allow Writes to run it')).toEqual({ text: 'The function pg_read_file cannot run read-only', writes: true })
  expect(readProblem('a read-only query does not see all of information_schema.triggers, but pg_trigger tells it: turn on Allow Writes to run it')).toEqual({
    text: 'A read-only query does not see all of information_schema.triggers, but pg_trigger tells it',
    writes: true,
  })
  expect(readProblem('permission denied to examine "data_directory"\nThis query does more than read data: turn on Allow Writes to run it.')).toEqual({ text: 'This query does more than read data', writes: true })
})

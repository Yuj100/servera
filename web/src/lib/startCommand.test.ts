import { expect, test } from 'vitest'
import { startText, typedStart, written } from './startCommand'

test('arguments are one line, quoted as a shell needs them', () => {
  expect(written(['/whoami', '--port', '8080', '--name=hello'])).toBe('/whoami --port 8080 --name=hello')
  expect(written(['run', 'two words', "it's", '$HOME', '*', ''])).toBe(`run 'two words' 'it'\\''s' '$HOME' '*' ''`)
})

test("a variable of the service is the shell's own, so that an edited line still has it", () => {
  expect(written(['--port', '${{PORT}}', '--url=http://${{ HOST }}/a b'])).toBe(`--port "$PORT" --url=http://"$HOST"'/a b'`)
})

test('a start command wins, and without either the image starts as it is', () => {
  expect(startText({ resources: {}, startCommand: 'npm start', startArgs: ['/app'] })).toBe('npm start')
  expect(startText({ resources: {}, startArgs: ['/app', '-v'] })).toBe('/app -v')
  expect(startText({ resources: {} })).toBe('')
})

test('a typed line is a start command, and what runs now once it says the same again', () => {
  const list = { resources: {}, startArgs: ['/app', 'two words'] }
  expect(typedStart('/app -v', list)).toEqual({ startCommand: '/app -v', startArgs: [] })
  expect(typedStart("/app 'two words'", list)).toEqual({ startCommand: undefined, startArgs: ['/app', 'two words'] })
  expect(typedStart('', list)).toEqual({ startCommand: undefined, startArgs: [] })
  expect(typedStart('/app', { resources: {}, startCommand: '/app' })).toEqual({ startCommand: '/app', startArgs: [] })
  expect(typedStart('/app')).toEqual({ startCommand: '/app', startArgs: [] })
})

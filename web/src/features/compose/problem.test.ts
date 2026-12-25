import { describe, expect, it } from 'vitest'
import { ApiError } from '@/lib/api'
import { isAway } from '@/lib/away'
import { isGone, leftOut, readProblem, whyNot } from './problem'

const web = (rest: string) => `services:\n  web:\n    image: nginx\n${rest}`
const invalid = (m: string) => `this is not a valid Compose file: ${m}`

// Each message is one the server really gives for the file beside it.
const cases: Array<[string, string, string, number | undefined, string]> = [
  ['a key indented less than its block', web('    ports: ["80:80"]\n   x: 1\n'), 'line 5: did not find expected key', 5, 'Line 5 is not indented like the ones above it.'],
  ['a key indented more', web('      ports: ["80:80"]\n'), 'line 4: mapping values are not allowed in this context', 4, 'Line 4 is not indented like the ones above it.'],
  ['a tab', 'services:\n  web:\n\timage: nginx\n', 'line 3: found character that cannot start any token', 3, 'Line 3 is indented with a tab: use spaces.'],
  ['no colon, noticed a line later', 'services:\n  web:\n    image nginx\n    ports: ["80:80"]\n', 'line 4: mapping values are not allowed in this context', 3, 'A “:” is missing on line 3.'],
  ['no colon on the last line', web('    ports\n'), "line 5: could not find expected ':'", 4, 'A “:” is missing on line 4.'],
  ['no colon above a list', web('    ports\n      - "80:80"\n  api:\n    image: node\n'), "line 6: could not find expected ':'", 4, 'A “:” is missing on line 4.'],
  ['an open bracket', web('    ports: ["80:80"\n    environment:\n      A: b\n'), "line 5: did not find expected ',' or ']'", 4, 'A “]” is missing on line 4.'],
  ['an open bracket with nothing in it', 'services: [\n', 'line 2: did not find expected node content', 1, 'A “]” is missing on line 1.'],
  ['a setting in a list', web('    environment:\n      - A=1\n      B: 2\n'), "line 6: did not find expected '-' indicator", 6, 'Line 6 is in a list: it starts with “-”.'],
  ['an open quote, noticed a line later', 'services:\n  web:\n    image: "nginx\n    ports: ["80:80"]\n', 'line 4: did not find expected key', 3, 'A quote is opened on line 3 and not closed.'],
  ['an open quote at the end', web('    command: "abc\n'), 'line 5: found unexpected end of stream', 4, 'A quote is opened on line 4 and not closed.'],
  ['a colon in a value', web('    command: echo a: b\n'), 'line 4: mapping values are not allowed in this context', 4, 'The value on line 4 has a “:” in it: put it in quotes.'],
  ['a key written twice', web('    image: redis\n'), 'construct errors: line 4: mapping key "image" already defined at line 3', 4, '“image” is here twice: it is already on line 3.'],
  ['an anchor that is not there', 'services:\n  web:\n    <<: *common\n    image: nginx\n', "line 3: unknown anchor 'common' referenced", 3, '“common” is not defined in this file.'],
  ['a value that starts with @', 'services:\n  web:\n    image: @nginx\n', 'line 3: found character that cannot start any token', 3, 'A value that starts with “@” goes in quotes.'],
  ['a list indented unevenly', web('    ports:\n      - "80:80"\n     - "81:81"\n'), 'line 6: did not find expected key', 6, 'Line 6 is not indented like the ones above it.'],
  ['a text, not a file', 'hello world\n', 'construct errors: line 1: cannot construct !!str `hello w...` into map[string]interface {}', 1, 'This is not a Compose file.'],
  ['another kind of file', 'apiVersion: v1\n', 'it has no services', undefined, 'This file has no services.'],
  ['a service without settings', 'services:\n  web: nginx\n', 'services.web must be a mapping', 2, '“web” takes settings below it, not a value.'],
  ['a value where a list goes', web('    ports: hello\n'), 'validating compose.yaml: services.web.ports must be a array', 4, '“ports” takes a list.'],
  ['a setting Compose does not have', web('    foo: bar\n'), 'validating compose.yaml: services.web.foo false schema', 4, 'Compose does not know “foo”.'],
  ['a service with a space', 'services:\n  "my web":\n    image: nginx\n', "validating compose.yaml: services additional properties 'my web' not allowed", 2, 'A service cannot be called “my web”.'],
  ['neither image nor build', 'services:\n  db:\n    image: postgres\n  web:\n    ports: ["80:80"]\n', 'service "web" has neither an image nor a build context specified: invalid compose project', 4, '“web” needs an image or a build.'],
  ['a service that is not there', web('    depends_on: [db]\n'), 'service "web" depends on undefined service "db": invalid compose project', 4, '“db” is not a service of this file.'],
  ['a volume that is not there', web('    volumes: ["data:/x"]\n'), 'service "web" refers to undefined volume data: invalid compose project', 4, "“data” is not among the file's volumes."],
  ['a size that is none', web('    mem_limit: lots\n'), "decoding failed due to the following error(s):\n\n'services[web].mem_limit' invalid size: 'lots'", 4, '“mem_limit” cannot be “lots”.'],
  ['a port that is none', web('    ports: ["abc:80"]\n'), 'invalid hostPort: abc', 4, '“abc” is not a port.'],
  ['a number that is none', web('    ports:\n      - target: x9\n'), 'error while interpolating services.web.ports.[].target: failed to cast to expected type: strconv.Atoi: parsing "x9": invalid syntax', 5, '“target” cannot be “x9”.'],
  ['a dollar that is no variable', web('    command: echo ${A\n'), 'invalid interpolation format for services.web.command.\nYou may need to escape any $ with another $.\necho ${A (it needs )', 4, 'A “$” that starts no variable is written “$$”.'],
  ['two settings that exclude each other', web('    container_name: a\n    scale: 2\n'), "services.web: can't set container_name and scale as container name must be unique: invalid compose project", 4, '“container_name” and “scale” exclude each other.'],
  ['two that say different things', web("    cpus: 1\n"), "services.web: can't set distinct values on 'cpus' and 'deploy.resources.limits.cpus': invalid compose project", 4, '“cpus” and “deploy.resources.limits.cpus” say different things.'],
  ['anything else about a setting', web('    environment:\n      - 5\n'), 'services.web.environment.[0]: invalid type int, expected a key=value string', 4, '“environment”: invalid type int, expected a key=value string.'],
  ['anything else about a service', web('    networks: [a]\n'), 'service web declares mutually exclusive `network_mode` and `networks`: invalid compose project', 2, '“web” declares mutually exclusive “network_mode” and “networks”.'],
  ['another file', 'services:\n  web:\n    extends:\n      file: common.yml\n      service: x\n', 'open /common.yml: no such file or directory', 4, 'common.yml is not part of this import: put what it holds in this file.'],
]

describe('readProblem', () => {
  it.each(cases)('%s', (_name, file, message, line, text) => {
    expect(readProblem(invalid(message), file)).toEqual({ line, text })
  })

  it('names the variables a file cannot be read without', () => {
    const file = web('    mem_limit: ${MEM}\n    cpus: ${CPUS}\n')
    expect(readProblem(invalid("decoding failed due to the following error(s):\n\n'services[web].mem_limit' invalid size: '' (it needs CPUS, MEM)"), file)).toEqual({
      line: 4,
      text: 'Give CPUS and MEM a value first.',
      needs: ['CPUS', 'MEM'],
    })
  })

  it('says what it does not know as it came', () => {
    expect(readProblem('could not fetch the file: 404 Not Found', 'https://example.com/x.yml')).toEqual({ line: undefined, text: 'Could not fetch the file: 404 Not Found.' })
    expect(readProblem(invalid('construct errors: line 2: something new'), 'a:\n  b\n')).toEqual({ line: 2, text: 'Something new.' })
  })

  it('finds a setting in its own service, not in the one before', () => {
    const file = 'services:\n  api:\n    ports: ["1:1"]\n  # web\n  web:\n    image: nginx\n\n    ports: no\n'
    expect(readProblem(invalid('validating compose.yaml: services.web.ports must be a array'), file).line).toBe(8)
    // One that the service does not have is marked at the service.
    expect(readProblem(invalid('services.api.environment.[0]: unexpected type map[string]interface {}'), file).line).toBe(2)
    expect(readProblem(invalid('services.api.environment must be a mapping'), file).line).toBe(2)
  })
})

describe('whyNot', () => {
  it('says that Servera did not answer, whoever noticed it', () => {
    for (const status of [0, 502, 503, 504]) expect(whyNot(new ApiError(status, `Request failed (${status})`))).toBe('Cannot reach Servera.')
  })
  it('names what was not found', () => {
    const gone = new ApiError(404, 'not found')
    expect([isGone(gone), isAway(gone), whyNot(gone)]).toEqual([true, false, 'This project no longer exists.'])
  })
  it('says anything else as it came', () => {
    const refused = new ApiError(422, 'web: a service cannot be named like its project')
    expect([isGone(refused), isAway(refused), whyNot(refused)]).toEqual([false, false, refused.message])
    expect([isGone(undefined), isAway(undefined)]).toEqual([false, false])
  })
})

describe('leftOut', () => {
  const plan = (...names: string[]) => ({ services: [], variables: [], skipped: names.map((name) => ({ name, reason: 'behind the profile debug' })) })
  const file = 'include:\n  - common.yml\nservices:\n  web:\n    image: nginx\n  adminer:\n    image: adminer\n    profiles: [debug]\n'

  it('names the services of a profile, and where it is written', () => {
    expect(leftOut(file.replace(/^include.*\n.*\n/, ''), plan('adminer'))).toEqual([{ line: 6, text: '“adminer” is not imported: it has a profile.' }])
    expect(leftOut('services:', plan('a', 'b'))[0].text).toBe('“a” and “b” are not imported: they have a profile.')
    expect(leftOut('services:', plan('a', 'b', 'c'))[0].text).toBe('3 services are not imported: they have a profile.')
  })
  it('says that included files stay behind', () => {
    expect(leftOut(file, plan())).toEqual([{ line: 1, text: 'The files this one includes are not imported.' }])
  })
  it('says which keys only another Servera knows, and where they are', () => {
    const notes = ['Networks: every service joins the project’s one private network.', 'x-servera.region: this Servera does not know it; a newer one may.']
    expect(leftOut('x-servera:\n  name: Shop\n  region: eu\nservices:\n  web:\n    image: nginx\n', { ...plan(), notes })).toEqual([{ line: 3, text: notes[1] }])
  })
  it('says nothing when everything comes', () => {
    expect(leftOut('services:\n  web:\n    image: nginx\n', { services: [], variables: [] })).toEqual([])
  })
})

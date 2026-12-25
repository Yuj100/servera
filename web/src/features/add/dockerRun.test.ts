import { describe, expect, it } from 'vitest'
import { readRun, runLine } from './dockerRun'
import { understand } from './understand'

describe('a docker run command', () => {
  const file = (command: string) => readRun(command)!.content

  it('becomes the Compose file that starts the same', () => {
    expect(readRun('docker run -d --restart=always -p 3001:3001 -v uptime-kuma:/app/data --name uptime-kuma louislam/uptime-kuma:1')).toEqual({
      image: 'louislam/uptime-kuma:1',
      content: `services:
  uptime-kuma:
    image: "louislam/uptime-kuma:1"
    ports:
      - "3001:3001"
    volumes:
      - "uptime-kuma:/app/data"
    restart: "always"
volumes:
  uptime-kuma:
`,
    })
  })

  it('is read over several lines, with quotes and short options in one', () => {
    const command = `$ sudo docker run -it -dp 8080:80 \\
  -e GREETING="hello world" -e 'PRICE=$5' -e EMPTY= \\
  --memory 512m -m1g nginx:1.27 nginx -g 'daemon off;'`
    expect(file(command)).toBe(`services:
  nginx:
    image: "nginx:1.27"
    command:
      - "nginx"
      - "-g"
      - "daemon off;"
    ports:
      - "8080:80"
    environment:
      GREETING: "hello world"
      PRICE: "$$5"
      EMPTY: ""
    mem_limit: "1g"
`)
  })

  it('is run without a shell, with another entrypoint as well', () => {
    expect(file('docker run --entrypoint /app acme/app --name "two words"')).toBe(`services:
  app:
    image: "acme/app"
    entrypoint:
      - "/app"
    command:
      - "--name"
      - "two words"
`)
    expect(file('docker run --entrypoint "" acme/app /app')).toContain('entrypoint:\n      - ""\n    command:\n      - "/app"\n')
  })

  it('is found among the other lines that were copied with it', () => {
    const block = '# Create the volume\ndocker volume create data\ndocker run -d \\\n  -v data:/data \\\n  acme/app:2\ndocker logs -f app'
    expect(runLine(block)).toBe('docker run -d -v data:/data acme/app:2')
    expect(readRun(block)?.image).toBe('acme/app:2')
  })

  it('ends where the next command begins', () => {
    for (const rest of ['&& docker ps', '; docker logs web', '| tee log', '> /dev/null', '# starts the web server', '&']) {
      expect(readRun(`docker run -d nginx ${rest}`)).toEqual({ image: 'nginx', content: 'services:\n  nginx:\n    image: "nginx"\n' })
    }
    expect(file('docker run -e "Q=a && b; c" -e COLOR=#fff nginx')).toContain('Q: "a && b; c"\n      COLOR: "#fff"')
    expect(file('docker run alpine echo $(date) done')).toContain('command:\n      - "echo"\n      - "done"')
  })

  it('asks for a value that only the shell of another machine knows', () => {
    expect(file('docker run -e SECRET_KEY=$(openssl rand -hex 32) -e API_KEY -e "URL=$URL" --user $(id -u):$(id -g) acme/app')).toBe(`services:
  app:
    image: "acme/app"
    environment:
      SECRET_KEY: "\${SECRET_KEY}"
      API_KEY: "\${API_KEY}"
      URL: "$URL"
`)
  })

  it('takes a folder of that machine as a folder, wherever it is', () => {
    const mounts = (options: string) => /volumes:\n((?: {6}.*\n)+)/.exec(file(`docker run ${options} nginx`))?.[1].match(/"[^"]+"/g)
    expect(mounts('-v $(pwd)/html:/usr/share/nginx/html:ro')).toEqual(['"./html:/usr/share/nginx/html:ro"'])
    expect(mounts('-v "$HOME/data":/data -v ${PWD}:/app -v /cache -v $(git rev-parse --show-toplevel)/etc:/etc/app')).toEqual(['".:/data"', '".:/app"', '"/cache"', '".:/etc/app"'])
    expect(mounts('--mount type=volume,source=db,target=/var/lib/db --mount type=bind,src=/srv,dst=/srv')).toEqual(['"db:/var/lib/db"', '"/srv:/srv"'])
  })

  it('names what the import cannot carry', () => {
    const content = file('docker run --privileged --network host --cap-add=NET_ADMIN --device /dev/dri --gpus all --init --pull always acme/app')
    for (const line of ['network_mode: "host"', 'privileged: true', '- "NET_ADMIN"', '- "/dev/dri"', 'gpus: "all"']) expect(content).toContain(line)
  })

  it('is only one with an image', () => {
    for (const text of ['docker run', 'docker run -d', 'docker run -p 80:80', 'docker ps', 'docker run nginx is easy', 'run nginx']) expect(understand(text).filter((m) => m.is === 'compose' && !m.image)).toEqual([])
    expect(understand('docker run -d -p 80:80')).toEqual([])
    expect(understand('docker run -d nginx')).toMatchObject([{ is: 'compose', image: 'nginx' }])
  })
})

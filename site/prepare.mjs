// Builds the site's content from docs/ (the documentation the CLI and the MCP server also serve):
// the guides, the architecture, the ADRs and the roadmap, with a home page. docs/ stays plain
// Markdown that reads well on GitHub; links that leave it (examples, scripts, templates, research
// notes) are pointed at the repository on GitHub here, so the site has no broken links.
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, posix, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const repo = resolve(here, '..')
const docs = join(repo, 'docs')
const out = join(here, 'content')
const github = 'https://github.com/servera-build/servera'

// What the site publishes, relative to docs/. The rest (research, design, formal) stays on GitHub.
const published = ['guides', 'architecture', 'adr', 'ROADMAP.md']

rmSync(out, { recursive: true, force: true })
mkdirSync(out, { recursive: true })
cpSync(join(here, 'home.md'), join(out, 'index.md'))
cpSync(join(here, 'public'), join(out, 'public'), { recursive: true }) // VitePress serves srcDir/public
if (existsSync(join(docs, 'images'))) cpSync(join(docs, 'images'), join(out, 'images'), { recursive: true })

// A link to a heading has to find it here and on GitHub, which make a heading's address differently: an
// apostrophe is a hyphen here and nothing there. VitePress looks only whether the page exists.
const slugs = [
  (h) => h.toLowerCase().replace(/[^\p{L}\p{N}_\- ]/gu, '').replace(/ /g, '-'),
  (h) => h.toLowerCase().normalize('NFKD').replace(/[\u0300-\u036F]/g, '').replace(/[\s~`!@#$%^&*()\-_+=[\]{}|\\;:"'“”‘’<>,.?/]+/g, '-').replace(/^-|-$/g, ''),
]
const lost = []
function look(file, hash, from) {
  if (!hash || !file.endsWith('.md') || !existsSync(file)) return
  const heads = [...readFileSync(file, 'utf8').replace(/^```[\s\S]*?^```/gm, '').matchAll(/^#+ (.+)$/gm)].map((m) => m[1].replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[`*]/g, '').trim())
  if (!heads.some((h) => slugs.every((slug) => slug(h) === hash))) lost.push(`${from}: #${hash} in ${relative(repo, file)}`)
}

const isPublished = (docsRel) => published.some((p) => docsRel === p || docsRel.startsWith(p + '/')) || docsRel.startsWith('images/')

function rewrite(md, fileDocsRel) {
  // [text](target) and ![alt](target), leaving absolute URLs, anchors and mail links alone.
  return md.replace(/(!?\[[^\]]*\]\()([^)\s]+)(\))/g, (all, open, target, close) => {
    if (/^(https?:|mailto:)/.test(target)) return all
    const [path, hash = ''] = target.split('#')
    if (!path) {
      look(join(docs, fileDocsRel), hash, fileDocsRel)
      return all
    }
    const abs = posix.normalize(posix.join(posix.dirname('docs/' + fileDocsRel), path))
    look(join(repo, abs), hash, fileDocsRel)
    if (abs.startsWith('docs/') && isPublished(abs.slice(5))) return all
    // Outside what the site publishes: the file or folder on GitHub.
    const onDisk = join(repo, abs)
    const kind = existsSync(onDisk) && statSync(onDisk).isDirectory() ? 'tree' : 'blob'
    return `${open}${github}/${kind}/main/${abs}${hash ? '#' + hash : ''}${close}`
  })
}

// HTML the documentation means as HTML; any other <word> in prose is a placeholder (<name>,
// <service>-<project>) that Vue would take for a tag, and {{ for an interpolation. An address in
// angle brackets is a link.
const html = new Set(['a', 'b', 'br', 'code', 'details', 'div', 'em', 'i', 'img', 'kbd', 'p', 'pre', 'span', 'strong', 'sub', 'summary', 'sup', 'table', 'tbody', 'td', 'th', 'thead', 'tr', 'ul', 'ol', 'li'])
function escapeProse(md) {
  let fence = null
  return md
    .split('\n')
    .map((line) => {
      const f = line.match(/^\s*(```+|~~~+)/)
      if (f) {
        if (!fence) fence = f[1]
        else if (line.trim().startsWith(fence)) fence = null
        return line
      }
      if (fence) return line
      // Leave inline code spans alone: the markdown renderer escapes them.
      return line
        .split(/(`+[^`]*`+)/)
        .map((part, i) =>
          i % 2 === 1
            ? part
            : part
                .replace(/<(\/?)([A-Za-z][\w.-]*)([^<>]*)>/g, (m, slash, tag, rest) => (html.has(tag.toLowerCase()) || rest.startsWith('://') ? m : `&lt;${slash}${tag}${m.slice(1 + slash.length + tag.length, -1)}&gt;`))
                .replace(/\{\{/g, '&#123;&#123;'),
        )
        .join('')
    })
    .join('\n')
}

function copy(docsRel) {
  const src = join(docs, docsRel)
  if (statSync(src).isDirectory()) {
    for (const name of readdirSync(src)) if (name.endsWith('.md') || statSync(join(src, name)).isDirectory()) copy(posix.join(docsRel, name))
    return
  }
  const dest = join(out, docsRel)
  mkdirSync(dirname(dest), { recursive: true })
  writeFileSync(dest, escapeProse(rewrite(readFileSync(src, 'utf8'), docsRel)))
}
for (const p of published) copy(p)
if (lost.length) {
  console.error(`Links to headings that are not there:\n  ${lost.join('\n  ')}`)
  process.exit(1)
}

// For AI assistants and coding agents (llmstxt.org): each guide as plain Markdown beside its page
// (/guides/installation.md), llms.txt listing them and llms-full.txt with all of them in one file;
// and robots.txt welcoming every crawler, AI search and training included.
const site = 'https://docs.servera.build'
const pub = join(out, 'public')
const guideFiles = readdirSync(join(docs, 'guides')).filter((f) => f.endsWith('.md')).sort()
const guides = guideFiles.map((f) => {
  const md = rewrite(readFileSync(join(docs, 'guides', f), 'utf8'), `guides/${f}`)
  const heading = md.match(/^# (.+)$/m)?.[1] ?? f
  const summary = md.replace(/^# .+$/m, '').trim().split(/\n\s*\n/)[0].replace(/\s+/g, ' ').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
  return { f, md, heading, summary }
})
mkdirSync(join(pub, 'guides'), { recursive: true })
for (const g of guides) writeFileSync(join(pub, 'guides', g.f), g.md)
const intro = `> Servera is an open-source platform that deploys your apps, databases and domains on servers you
> control: push to deploy, previews for pull requests, managed databases with backups and
> point-in-time recovery, one-click templates, a CLI and an MCP server for AI agents, and a Mac app.

Install it on a server (Ubuntu 24.04 or 26.04, 2 GB of RAM) with
\`curl -fsSL https://get.servera.build | sudo bash\`. Source: ${github}. Home: https://servera.build.`
writeFileSync(join(pub, 'llms.txt'), `# Servera documentation\n\n${intro}\n\n## Guides\n\n` +
  guides.map((g) => `- [${g.heading}](${site}/guides/${g.f}): ${g.summary.slice(0, 180)}${g.summary.length > 180 ? '…' : ''}`).join('\n') +
  `\n\n## Optional\n\n- [All guides in one file](${site}/llms-full.txt)\n- [Architecture](${site}/architecture/overview)\n- [Decision records](${site}/adr/README)\n`)
writeFileSync(join(pub, 'llms-full.txt'), `# Servera documentation\n\n${intro}\n\n` + guides.map((g) => g.md.trim()).join('\n\n---\n\n') + '\n')
writeFileSync(join(pub, 'robots.txt'), 'User-agent: *\nAllow: /\n\nSitemap: https://docs.servera.build/sitemap.xml\n')

console.log(`content: ${relative(repo, out)} from docs/, with ${guides.length} guides for agents`)

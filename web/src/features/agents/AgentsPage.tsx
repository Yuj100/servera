import { Link, useNavigate } from '@tanstack/react-router'
import {
  Activity,
  ArrowRight,
  Check,
  Copy,
  Database,
  FileCode2,
  Globe,
  KeyRound,
  Rocket,
  ScrollText,
  ShieldCheck,
  type LucideIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { listClass, PageHeader, Section } from '@/components/OldPane'
import { Button } from '@/components/ui/Button'
import { CopyInline } from '@/components/ui/CopyField'
import { InfoTip } from '@/components/ui/InfoTip'
import { Tooltip } from '@/components/ui/Tooltip'
import { useCopy } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { Highlighted, type Lang } from '@/lib/highlight'
import { useTokens } from '@/lib/queries'
import { AgentMark } from './AgentMark'

/** The agents `servera mcp install --agent` configures, and where each keeps its MCP servers. */
const AGENTS: Array<{ id: string; name: string; command: string; where: string }> = [
  { id: 'claude', name: 'Claude Code', command: 'servera mcp install', where: 'Registers it with claude mcp add for your user; --project registers it for this repository.' },
  { id: 'cursor', name: 'Cursor', command: 'servera mcp install --agent cursor', where: 'Writes ~/.cursor/mcp.json; --project writes .cursor/mcp.json.' },
  { id: 'vscode', name: 'VS Code', command: 'servera mcp install --agent vscode --project', where: 'Writes .vscode/mcp.json in this repository.' },
  { id: 'codex', name: 'Codex', command: 'servera mcp install --agent codex', where: 'Writes ~/.codex/config.toml; --project writes .codex/config.toml.' },
  { id: 'gemini', name: 'Gemini CLI', command: 'servera mcp install --agent gemini', where: 'Writes ~/.gemini/settings.json; --project writes .gemini/settings.json.' },
  { id: 'windsurf', name: 'Windsurf', command: 'servera mcp install --agent windsurf', where: 'Writes ~/.codeium/windsurf/mcp_config.json.' },
]
const STDIO = '{ "mcpServers": { "servera": { "command": "servera", "args": ["mcp"] } } }'

const CAPABILITIES: Array<{ icon: LucideIcon; title: string; detail: string }> = [
  { icon: Rocket, title: 'Deploy', detail: 'A directory, a Git repository or a Docker image, with its build and start settings.' },
  { icon: Database, title: 'Databases', detail: 'Postgres, MySQL, MariaDB, Redis and MongoDB, with backups, restores and versions.' },
  { icon: ScrollText, title: 'Logs', detail: 'Build and runtime logs, and why a deploy failed, so it can fix it.' },
  { icon: Globe, title: 'Domains & variables', detail: 'Custom domains, variables with references, TCP proxies.' },
  { icon: Activity, title: 'Operate', detail: 'Metrics, commands in containers, restarts, scaling.' },
  { icon: FileCode2, title: 'Config as code', detail: 'servera.ts in the repository, applied and generated.' },
]

const GUARDRAILS: Array<{ title: string; detail: string }> = [
  { title: 'Your rights, no more', detail: 'An agent acts as the person or token it signs in with, and a token can be limited to projects and a role.' },
  { title: 'Asks before deleting', detail: 'Deleting a project, environment or service needs its name again, and agents ask you before destructive tools.' },
  { title: 'Stops when revoked', detail: 'Revoke its token in Settings and the agent loses access at once.' },
]

/**
 * How to let an AI agent (Claude Code, Cursor, Codex…) deploy and operate projects here, in the
 * settings' form (experience.md, "Agents"): one prompt that has the agent set itself up, the same
 * steps by hand for each agent, a token for agents without a browser, a note for the repository;
 * beside them who is signed in, the guardrails and what an agent can do. Agents act through the
 * servera CLI's MCP server with the rights of whoever signs in.
 */
export function AgentsPage() {
  const origin = window.location.origin
  const install = `curl -fsSL ${origin}/cli/install.sh | sh`
  const navigate = useNavigate()
  const [agent, setAgent] = useState('claude')
  const prompt = [
    'Set up Servera for this project and deploy it:',
    `1. Install the CLI: \`${install}\``,
    `2. Sign in: \`servera login ${origin}\`. Tell me the code it shows; I approve it in the browser.`,
    '3. Add its MCP server for yourself: `servera mcp install` (or `--agent <yours>`), then reload your tools.',
    '4. With the servera tools: create a project, add the databases this code uses, set its variables, deploy this directory, give it a domain, and tell me the URL.',
    'Ask me before deleting anything.',
  ].join('\n')
  const selected = AGENTS.find((a) => a.id === agent)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto max-w-[1240px] px-4 sm:px-8 lg:px-10 pt-6 sm:pt-10 pb-24">
        <PageHeader
          title="Agents"
          summary="Your AI agent creates services and databases, deploys, reads the logs and fixes what failed, with your rights."
          action={
            <div className="flex items-center gap-2" role="list" aria-label="Works with">
              {AGENTS.map((a) => (
                <Tooltip key={a.id} content={a.name}>
                  <button
                    type="button"
                    role="listitem"
                    aria-label={`Set up ${a.name}`}
                    onClick={() => {
                      setAgent(a.id)
                      document.getElementById('set-up')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
                    }}
                    className="rounded-control transition-transform duration-surface hover:-translate-y-0.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-fg"
                  >
                    <AgentMark id={a.id} size={28} />
                  </button>
                </Tooltip>
              ))}
            </div>
          }
        />

        <div className="grid grid-cols-1 gap-14 lg:grid-cols-[minmax(0,1fr)_300px]">
          <div className="flex min-w-0 flex-col gap-10">
            <Section
              title="Paste into your agent"
              info="Your agent installs the CLI, asks you to approve its sign-in on this dashboard, connects itself to Servera and deploys this project. You approve each step it asks about."
              action={<CopyPromptButton text={prompt} />}
            >
              <pre className="ai-edge rounded-card bg-log-bg px-5 py-4 font-mono text-caption leading-[1.75] whitespace-pre-wrap shadow-[inset_0_0_0_1px_var(--border)]">
                <Highlighted code={prompt} lang="prose" />
              </pre>
            </Section>

            <section id="set-up" className="scroll-mt-6">
              <Section title="Set up by hand" info="Once per computer. The prompt above does the same steps for you.">
                <div className="flex flex-wrap gap-1" role="radiogroup" aria-label="Agent">
                  {[...AGENTS, { id: 'other', name: '' }].map((a) => {
                    const chip = (
                      <button
                        key={a.id}
                        type="button"
                        role="radio"
                        aria-checked={agent === a.id}
                        aria-label={a.name || 'Another agent'}
                        onClick={() => setAgent(a.id)}
                        className={cn(
                          'inline-flex h-8 items-center gap-1.5 rounded-control pl-1.5 text-caption font-medium whitespace-nowrap transition-[background-color,box-shadow,color] duration-surface',
                          a.name ? 'pr-2.5' : 'pr-1.5',
                          agent === a.id ? 'bg-surface-2 text-fg shadow-[0_0_0_1px_var(--border-strong)]' : 'text-fg-muted hover:bg-surface-2/60 hover:text-fg',
                        )}
                      >
                        <AgentMark id={a.id} size={20} />
                        {a.name}
                      </button>
                    )
                    return a.name ? chip : <Tooltip key={a.id} content="Another agent (MCP over stdio)">{chip}</Tooltip>
                  })}
                </div>
                <ol className={cn(listClass, 'mt-2 border-t border-border')}>
                  <Step n={1} title="Install the CLI" tip="It matches this installation's version and is checked against the release's checksums.">
                    <Snippet code={install} lang="shell" />
                  </Step>
                  <Step n={2} title="Sign in" tip="Opens this dashboard to approve the code it shows. The token stays on your computer.">
                    <Snippet code={`servera login ${origin}`} lang="shell" />
                  </Step>
                  <Step
                    n={3}
                    title={selected ? `Connect ${selected.name}` : 'Connect your agent'}
                    tip={selected ? selected.where : 'Any agent that starts MCP servers over stdio: add this to its MCP settings.'}
                  >
                    <div key={agent} className="rise-in [animation-duration:260ms]">
                      {selected ? <Snippet code={selected.command} lang="shell" /> : <Snippet code={STDIO} lang="json" />}
                    </div>
                  </Step>
                </ol>
              </Section>
            </section>

            <Section
              title="Without a browser"
              info="For CI jobs, servers and cloud agents. Limit the token to the projects it needs, with the least role that does the job, and an expiry. The MCP server and every CLI command read these variables."
              action={
                <Button size="sm" icon={<KeyRound className="size-4" />} onClick={() => void navigate({ to: '/settings/$pane', params: { pane: 'tokens' } })}>
                  Create Token
                </Button>
              }
            >
              <Snippet code={`export SERVERA_URL=${origin}\nexport SERVERA_TOKEN=srv_…`} lang="shell" />
            </Section>

            <Section
              title="Tell the next agent"
              info="An AGENTS.md in the repository tells any agent how the project is deployed. servera.ts describes the services, databases, variables and domains: servera config generate writes it from what runs now, servera config apply applies it."
            >
              <Snippet
                title="AGENTS.md"
                lang="markdown"
                code={[
                  '## Deploying',
                  `This project runs on Servera (${origin}).`,
                  '- `servera up` deploys this directory; `servera logs` shows how it runs.',
                  '- Infrastructure is in servera.ts; change it, then `servera config apply`.',
                  '- Never print or commit secrets; variables hold them.',
                ].join('\n')}
              />
            </Section>
          </div>

          <aside className="flex flex-col gap-10">
            <SignedIn />
            <Section title="Guardrails">
              <ul className={listClass}>
                {GUARDRAILS.map((g) => (
                  <li key={g.title} className="flex gap-3 px-3 py-3">
                    <ShieldCheck className="mt-0.5 size-4 shrink-0 text-success" />
                    <span className="min-w-0">
                      <span className="block text-body font-medium">{g.title}</span>
                      <span className="mt-0.5 block text-caption text-fg-muted">{g.detail}</span>
                    </span>
                  </li>
                ))}
              </ul>
            </Section>
            <Section title="What it can do">
              <ul className={listClass}>
                {CAPABILITIES.map(({ icon: Icon, title, detail }) => (
                  <Tooltip key={title} content={<span className="block max-w-60 leading-relaxed">{detail}</span>} side="left">
                    <li tabIndex={0} className="flex cursor-default items-center gap-3 px-3 py-2.5 text-body outline-none hover:bg-surface-2/60 focus-visible:bg-surface-2">
                      <Icon className="size-4 text-fg-muted" />
                      {title}
                    </li>
                  </Tooltip>
                ))}
              </ul>
            </Section>
          </aside>
        </div>
      </div>
    </div>
  )
}

/** The agents and CLIs signed in, by last use. */
function SignedIn() {
  const tokens = useTokens()
  const list = [...(tokens.data ?? [])].sort((a, b) => (b.lastUsedAt ?? '').localeCompare(a.lastUsedAt ?? ''))
  return (
    <Section
      title="Signed in"
      count={tokens.data ? list.length : undefined}
      action={
        <Link to="/settings/$pane" params={{ pane: 'tokens' }} className="inline-flex items-center gap-1 text-caption font-medium text-fg-muted transition-colors hover:text-fg">
          Manage <ArrowRight className="size-3.5" />
        </Link>
      }
    >
      {tokens.isPending ? (
        <p className="text-caption text-fg-muted">Loading…</p>
      ) : list.length === 0 ? (
        <p className="text-body text-fg-muted">No agent or CLI yet.</p>
      ) : (
        <ul className={listClass}>
          {list.slice(0, 4).map((t) => (
            <li key={t.id} className="flex items-baseline justify-between gap-3 px-3 py-2.5 text-body">
              <span className="min-w-0 truncate font-medium">{t.name}</span>
              <span className="shrink-0 text-caption text-fg-muted">{t.lastUsedAt ? relativeTime(t.lastUsedAt) : 'unused'}</span>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function Step({ n, title, tip, children }: { n: number; title: string; tip?: string; children: ReactNode }) {
  return (
    <li className="flex gap-4 px-3 py-5">
      <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-surface-2 text-caption font-semibold text-fg-muted tabular-nums shadow-[inset_0_0_0_1px_var(--border)]">
        {n}
      </span>
      <div className="min-w-0 flex-1">
        <p className="flex h-6 items-center gap-1 text-body font-semibold">
          {title}
          {tip && <InfoTip>{tip}</InfoTip>}
        </p>
        <div className="mt-2.5">{children}</div>
      </div>
    </li>
  )
}

/** A command or snippet, highlighted, with its copy button. */
function Snippet({ code, lang, title }: { code: string; lang: Lang; title?: string }) {
  const oneLine = !code.includes('\n') && !title
  return (
    <div className="overflow-hidden rounded-card bg-log-bg shadow-[inset_0_0_0_1px_var(--border)]">
      {title && (
        <div className="flex h-9 items-center border-b border-border pr-1.5 pl-3.5">
          <span className="font-mono text-caption text-fg-muted">{title}</span>
          <span className="flex-1" />
          <CopyInline value={code} label={`Copy ${title}`} />
        </div>
      )}
      <div className={cn('flex', oneLine ? 'items-center' : 'items-start')}>
        <pre
          className={cn(
            'min-w-0 flex-1 px-3.5 py-2.5 font-mono text-caption leading-relaxed',
            lang === 'markdown' || lang === 'prose' ? 'whitespace-pre-wrap' : 'overflow-x-auto',
          )}
        >
          <Highlighted code={code} lang={lang} />
        </pre>
        {!title && (
          <div className={cn('pr-1.5', !oneLine && 'pt-1.5')}>
            <CopyInline value={code} />
          </div>
        )}
      </div>
    </div>
  )
}

/** The prompt's copy button: the page's one primary action. */
function CopyPromptButton({ text }: { text: string }) {
  const { copied, copy } = useCopy(text)
  return (
    <button
      type="button"
      onClick={copy}
      className="inline-flex h-8 items-center gap-1.5 rounded-control bg-fg px-3 text-caption font-semibold text-bg transition-[opacity,scale] duration-press hover:opacity-90 active:scale-[0.97]"
    >
      {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {copied ? 'Copied' : 'Copy prompt'}
    </button>
  )
}

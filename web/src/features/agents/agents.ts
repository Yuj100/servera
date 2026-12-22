/** An agent that `servera mcp install` configures, and where it keeps its MCP servers. */
export interface Agent {
  id: string
  name: string
  /** How a name says that it is this one: "Claude Code on alex-macbook", "claude-reviewer". */
  match: RegExp
  install: string
  where: string
}

export const AGENTS: Agent[] = [
  { id: 'claude', name: 'Claude Code', match: /\bclaude\b/i, install: 'servera mcp install', where: 'Adds it for your user; --project adds it to this repository' },
  { id: 'cursor', name: 'Cursor', match: /\bcursor\b/i, install: 'servera mcp install --agent cursor', where: 'Writes ~/.cursor/mcp.json; --project writes .cursor/mcp.json' },
  { id: 'vscode', name: 'VS Code', match: /\b(vs ?code|copilot)\b/i, install: 'servera mcp install --agent vscode --project', where: 'Writes .vscode/mcp.json in this repository' },
  { id: 'codex', name: 'Codex', match: /\bcodex\b/i, install: 'servera mcp install --agent codex', where: 'Writes ~/.codex/config.toml; --project writes .codex/config.toml' },
  { id: 'gemini', name: 'Gemini CLI', match: /\bgemini\b/i, install: 'servera mcp install --agent gemini', where: 'Writes ~/.gemini/settings.json; --project writes .gemini/settings.json' },
  { id: 'windsurf', name: 'Windsurf', match: /\bwindsurf\b/i, install: 'servera mcp install --agent windsurf', where: 'Writes ~/.codeium/windsurf/mcp_config.json' },
]

/** The agent a token is named after, if it is. */
export const agentNamed = (name: string): Agent | undefined => AGENTS.find((a) => a.match.test(name))

const installCLI = (origin: string) => `curl -fsSL ${origin}/cli/install.sh | sh`

/** What any agent needs to be told to set itself up here and deploy what it is working on. */
export const setUpPrompt = (origin: string) =>
  [
    'Set up Servera for this project and deploy it:',
    `1. Install the CLI: \`${installCLI(origin)}\``,
    `2. Sign in: \`servera login ${origin}\`. Tell me the code it shows; I approve it in the browser.`,
    '3. Add its MCP server for yourself: `servera mcp install` (or `--agent <yours>`), then reload your tools.',
    '4. With the servera tools: create a project, add the databases this code uses, set its variables, deploy this directory, give it a domain, and tell me the URL.',
    'Ask me before deleting anything.',
  ].join('\n')

/** The same by hand, for one agent; without one, up to where its own settings begin. */
export const setUpCommands = (origin: string, agent?: Agent) => [installCLI(origin), `servera login ${origin}`, ...(agent ? [agent.install] : [])].join('\n')

/** Where no browser can approve a sign-in, a token stands in for it. */
export const setUpWithToken = (origin: string, agent?: Agent) =>
  [installCLI(origin), `export SERVERA_URL=${origin}`, 'export SERVERA_TOKEN=srv_…', ...(agent ? [agent.install] : [])].join('\n')

/** For an agent that `servera mcp install` does not know. */
export const MCP_SETTINGS = JSON.stringify({ mcpServers: { servera: { command: 'servera', args: ['mcp'] } } }, null, 2)

/** Tells whoever works on the repository next how it is deployed. */
export const agentsFile = (origin: string) =>
  [
    '## Deploying',
    `This project runs on Servera (${origin}).`,
    '- `servera up` deploys this directory; `servera logs` shows how it runs.',
    '- Infrastructure is in servera.ts; change it, then `servera config apply`.',
    '- Never print or commit secrets; variables hold them.',
  ].join('\n')

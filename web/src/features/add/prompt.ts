/**
 * What an agent needs to put something online by itself: how to reach this installation, and what to
 * ask before. Without a wish it is for the code the agent already works on.
 */
export function agentPrompt(wish: string, origin: string, project?: string): string {
  const where = project ? `open the project "${project}"` : 'create a project'
  const [task, work] = wish.trim()
    ? [`Build this and deploy it on Servera (${origin}): ${wish.trim()}`, `Write the code, then with the servera tools ${where}, add the databases it needs, set its variables, deploy it`]
    : [`Set up Servera (${origin}) for this code and deploy it.`, `With the servera tools ${where}, add the databases this code uses, set its variables, deploy this directory`]
  return `${task}

1. Install the Servera CLI: \`curl -fsSL ${origin}/cli/install.sh | sh\`
2. Sign in: \`servera login ${origin}\`. Tell me the code it shows; I approve it in the browser.
3. Add its MCP server for yourself: \`servera mcp install\` (or \`--agent <yours>\`), then reload your tools.
4. ${work}, give it a domain, and tell me the URL.
Ask me before deleting anything.`
}

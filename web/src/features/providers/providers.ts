export type Provider = {
  id: string
  mark: string
  name: string
  adapter: string
  note: string
}

// Adapter notes come from docs/local-single-user-v1-plan.md. They are not a live check.
export const providers: Provider[] = [
  {
    id: 'openai',
    mark: 'O',
    name: 'OpenAI',
    adapter: 'Codex CLI',
    note: 'An offline adapter exists. The native tool contract is still open.',
  },
  {
    id: 'anthropic',
    mark: 'A',
    name: 'Anthropic',
    adapter: 'Claude Code',
    note: 'An offline adapter exists and a small native probe was recorded.',
  },
  {
    id: 'google',
    mark: 'G',
    name: 'Google',
    adapter: 'Gemini via Antigravity CLI (agy)',
    note: 'No adapter yet. The legacy Gemini CLI adapter does not count as agy support.',
  },
  {
    id: 'opencode',
    mark: 'OC',
    name: 'OpenCode',
    adapter: 'OpenCode CLI',
    note: 'A pinned adapter exists for the synthetic flow. It needs a new check for release.',
  },
]

export const roles = [
  { role: 'Planner', mode: 'Read-only', llm: true },
  { role: 'Test author', mode: 'Scoped tests', llm: true },
  { role: 'Developer', mode: 'Scoped write', llm: true },
  { role: 'Reviewer', mode: 'Read-only', llm: true },
  { role: 'Independent verifier', mode: 'Offline container', llm: false },
  { role: 'Publisher', mode: 'Draft PR only', llm: false },
]

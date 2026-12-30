// How to point common clients at this gateway (landing page).
import { KEY_PLACEHOLDER } from './snippets'

export interface SetupLine {
  text: string
  /** A line the user has to change; everything else stays as it was. */
  changed?: boolean
}

export interface ClientSetup {
  key: 'claude-code' | 'codex' | 'python' | 'node' | 'curl'
  label: string
  /** Where the lines go. */
  place: string
  lines: SetupLine[]
}

/** Models named in the samples, per API. */
export interface SetupModels {
  chat: string
  responses: string
}

export function clientSetups(origin: string, models: SetupModels, siteName: string): ClientSetup[] {
  const base = `${origin}/v1`
  const chat = JSON.stringify(models.chat)
  return [
    {
      key: 'claude-code',
      label: 'Claude Code',
      place: '终端环境变量',
      lines: [
        { text: `export ANTHROPIC_BASE_URL="${origin}"`, changed: true },
        { text: `export ANTHROPIC_AUTH_TOKEN="${KEY_PLACEHOLDER}"`, changed: true },
        { text: '' },
        { text: 'claude' },
      ],
    },
    {
      key: 'codex',
      label: 'Codex',
      place: '~/.codex/config.toml',
      lines: [
        { text: `model = ${JSON.stringify(models.responses)}` },
        { text: 'model_provider = "omnigate"', changed: true },
        { text: '' },
        { text: '[model_providers.omnigate]', changed: true },
        { text: `name = ${JSON.stringify(siteName)}`, changed: true },
        { text: `base_url = "${base}"`, changed: true },
        { text: 'env_key = "OMNIGATE_API_KEY"', changed: true },
        { text: 'wire_api = "responses"', changed: true },
      ],
    },
    {
      key: 'python',
      label: 'Python',
      place: 'OpenAI SDK',
      lines: [
        { text: 'from openai import OpenAI' },
        { text: '' },
        { text: 'client = OpenAI(' },
        { text: `    base_url="${base}",`, changed: true },
        { text: `    api_key="${KEY_PLACEHOLDER}",`, changed: true },
        { text: ')' },
        { text: 'client.chat.completions.create(' },
        { text: `    model=${chat},` },
        { text: '    messages=[{"role": "user", "content": "你好"}],' },
        { text: ')' },
      ],
    },
    {
      key: 'node',
      label: 'Node.js',
      place: 'OpenAI SDK',
      lines: [
        { text: 'import OpenAI from \'openai\'' },
        { text: '' },
        { text: 'const client = new OpenAI({' },
        { text: `  baseURL: '${base}',`, changed: true },
        { text: `  apiKey: '${KEY_PLACEHOLDER}',`, changed: true },
        { text: '})' },
        { text: 'await client.chat.completions.create({' },
        { text: `  model: ${chat},` },
        { text: '  messages: [{ role: \'user\', content: \'你好\' }],' },
        { text: '})' },
      ],
    },
    {
      key: 'curl',
      label: 'curl',
      place: '终端',
      lines: [
        { text: `curl ${base}/chat/completions \\`, changed: true },
        { text: `  -H "Authorization: Bearer ${KEY_PLACEHOLDER}" \\`, changed: true },
        { text: '  -H "Content-Type: application/json" \\' },
        { text: '  -d \'{' },
        { text: `    "model": ${chat},` },
        { text: '    "messages": [{"role": "user", "content": "你好"}]' },
        { text: '  }\'' },
      ],
    },
  ]
}

export function setupText(s: ClientSetup): string {
  return s.lines.map(l => l.text).join('\n')
}

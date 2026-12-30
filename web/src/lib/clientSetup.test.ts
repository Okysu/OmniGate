import { describe, expect, it } from 'vitest'
import { clientSetups, setupText } from './clientSetup'

const setups = clientSetups('https://gate.example', { chat: 'chat-model', responses: 'resp-model' }, 'My Gate')
const text = (key: string) => setupText(setups.find(s => s.key === key)!)

describe('clientSetups', () => {
  it('uses the bare origin for Anthropic clients and /v1 for the others', () => {
    expect(text('claude-code')).toContain('ANTHROPIC_BASE_URL="https://gate.example"')
    for (const key of ['codex', 'python', 'node', 'curl'])
      expect(text(key)).toContain('https://gate.example/v1')
  })
  it('marks every line holding the address or the key as changed', () => {
    for (const s of setups) {
      for (const l of s.lines) {
        if (/gate\.example|og-/.test(l.text))
          expect(l.changed, l.text).toBe(true)
      }
    }
  })
  it('names the given models', () => {
    expect(text('codex')).toContain('model = "resp-model"')
    expect(text('python')).toContain('model="chat-model"')
  })
})

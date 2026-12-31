import { describe, expect, it } from 'vitest'
import { VENDOR_SUGGESTIONS } from './modelInfoForm'
import { VENDOR_ICON_IDS, vendorIcon } from './vendorIcons'

const id = (vendor: string, model = '') => vendorIcon(vendor, model)?.id ?? null

describe('vendorIcon', () => {
  it('covers every suggested vendor', () => {
    expect(VENDOR_SUGGESTIONS.filter(v => !id(v))).toEqual([])
  })

  it('has a file for every rule', () => {
    const files = Object.keys(import.meta.glob('../assets/vendors/*.svg')).map(f => f.replace(/^.*\/|\.svg$/g, ''))
    expect([...VENDOR_ICON_IDS].sort()).toEqual(files.sort())
  })

  it('prefers the entered vendor over the model name', () => {
    expect(id('OpenAI', 'deepseek-v3')).toBe('openai')
    expect(id('某个厂商', 'deepseek-v3')).toBe('deepseek')
    expect(id('某个厂商', 'my-model')).toBeNull()
  })

  it.each([
    ['gpt-5.1-codex', 'openai'], ['o3-mini', 'openai'], ['openai/gpt-oss-120b', 'openai'], ['claude-opus-5-6', 'anthropic'],
    ['gemini-3-pro', 'google'], ['deepseek-flash', 'deepseek'], ['Qwen/Qwen3-Max', 'qwen'], ['kimi-k2', 'moonshot'],
    ['glm-5.3-flash', 'zhipu'], ['MiniMax-M2', 'minimax'], ['doubao-seed-1.6', 'doubao'], ['hunyuan-turbo', 'hunyuan'],
    ['ernie-4.5', 'baidu'], ['grok-4', 'xai'], ['mixtral-8x7b', 'mistral'], ['nvidia/llama-3.1-nemotron-70b', 'nvidia'],
    ['meta-llama/Llama-4', 'meta'], ['text-embedding-3-small', 'openai'], ['bge-m3', 'baai'], ['model-o1x', null], ['auto', null], ['internal-router', null], ['internlm3-8b', 'internlm'],
  ])('recognises %s', (model, want) => {
    expect(id('', model)).toBe(want)
  })
})

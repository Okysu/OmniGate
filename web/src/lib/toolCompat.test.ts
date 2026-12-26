import { describe, expect, it } from 'vitest'
import { buildToolCompat, compatGroups, compatNote, overrideRows, toolCompatSummary, toolPolicyOf } from './toolCompat'

describe('tool policy', () => {
  it('sends nothing while everything is automatic', () => {
    expect(buildToolCompat({}, [], ['m'])).toBeUndefined()
    expect(buildToolCompat({ mode: 'auto', webSearch: 'auto' }, [{ model: 'm', policy: {} }], ['m'])).toBeUndefined()
  })
  it('keeps auto in overrides and drops overrides of removed models', () => {
    const t = buildToolCompat({ webSearch: 'drop' }, [
      { model: 'm', policy: { webSearch: 'auto' } },
      { model: 'gone', policy: { mode: 'off' } },
      { model: '', policy: { mode: 'off' } },
    ], ['m'])
    expect(t).toEqual({ webSearch: 'drop', models: { m: { webSearch: 'auto' } } })
    expect(overrideRows(t)).toEqual([{ model: 'm', policy: { webSearch: 'auto' } }])
    expect(toolPolicyOf(t)).toEqual({ webSearch: 'drop' })
    expect(toolCompatSummary(t!)).toBe('联网搜索：移除后继续；1 个模型单独设置')
  })
})

describe('compat notes', () => {
  it('groups conversions, downgrades and drops', () => {
    const g = compatGroups('client_metadata,tools.namespace(collaboration:2 mail:1),tools.custom(apply_patch),reasoning_effort(xhigh->max),tools[].type=web_search_preview')
    expect(g.map(x => x.kind)).toEqual(['convert', 'degrade', 'drop'])
    expect(g[0]!.items.map(i => i.text)).toEqual(['展开命名空间 collaboration（2 个工具）、mail（1 个工具）', '自定义工具转为函数 apply_patch'])
    expect(g[1]!.items[0]!.text).toBe('reasoning_effort(xhigh->max)')
    expect(g[2]!.items.map(i => i.text)).toEqual(['客户端元数据 client_metadata', '联网搜索（上游协议不支持）'])
  })
  it('shows unknown codes as they are', () => {
    expect(compatNote('cache_control')).toEqual({ kind: 'drop', text: 'cache_control', code: 'cache_control' })
    expect(compatNote('tool_choice(allowed_tools->tools)').kind).toBe('convert')
    expect(compatGroups('')).toEqual([])
  })
})

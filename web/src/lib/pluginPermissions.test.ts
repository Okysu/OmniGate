import type { PluginPermissions, PluginRoute } from './types'
import { describe, expect, it } from 'vitest'
import { describePermission, describeRoute, flattenPermissions, formatBytes, groupPermissions, permissionDiffItems, routeKey } from './pluginPermissions'

const perms: PluginPermissions = {
  network: ['api.deepseek.com', '$baseUrl'],
  secrets: ['apiKey', 'orgId'],
  storage: { maxKeys: 100, maxBytes: 65536 },
  schedule: ['balance.get'],
  dangerous: [],
}

describe('flattenPermissions', () => {
  it('matches the server flatten() format, sorted', () => {
    expect(flattenPermissions(perms)).toEqual([
      'network:$baseUrl',
      'network:api.deepseek.com',
      'schedule:balance.get',
      'secret:apiKey',
      'secret:orgId',
      'storage:100keys/65536B',
    ])
  })

  it('tolerates null lists', () => {
    expect(flattenPermissions({ network: null, secrets: null, schedule: null, dangerous: null })).toEqual([])
    expect(flattenPermissions(null)).toEqual([])
  })
})

describe('describePermission', () => {
  it('explains $baseUrl and wildcards', () => {
    expect(describePermission('network:$baseUrl').label).toBe('渠道 Base URL 所在主机')
    expect(describePermission('network:*.example.com').label).toBe('example.com 的所有子域名')
    expect(describePermission('network:api.x.com')).toMatchObject({ category: 'network', label: 'api.x.com' })
  })

  it('explains secrets, schedules and storage', () => {
    expect(describePermission('secret:apiKey').label).toBe('渠道主 API Key')
    expect(describePermission('secret:orgId').label).toBe('插件密钥「orgId」')
    expect(describePermission('schedule:balance.get').label).toBe('余额（balance.get）')
    expect(describePermission('schedule:custom.foo').label).toBe('custom.foo')
    expect(describePermission('storage:100keys/65536B').label).toBe('最多 100 个键，共 64 KiB')
    expect(describePermission('dangerous:secrets:plaintext')).toMatchObject({ category: 'dangerous', label: 'secrets:plaintext' })
    expect(describePermission('weird').category).toBe('other')
  })

  it('formats byte sizes', () => {
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1536)).toBe('1.5 KiB')
    expect(formatBytes(1048576)).toBe('1 MiB')
  })
})

describe('permissionDiffItems', () => {
  it('marks added, unchanged and removed permissions', () => {
    const items = permissionDiffItems(perms, { added: ['network:api.deepseek.com', 'secret:orgId'], removed: ['network:old.example.com'] })
    const byKey = Object.fromEntries(items.map(i => [i.key, i.status]))
    expect(byKey).toEqual({
      'network:$baseUrl': 'unchanged',
      'network:api.deepseek.com': 'added',
      'schedule:balance.get': 'unchanged',
      'secret:apiKey': 'unchanged',
      'secret:orgId': 'added',
      'storage:100keys/65536B': 'unchanged',
      'network:old.example.com': 'removed',
    })
  })

  it('handles a null diff (builtin versions)', () => {
    expect(permissionDiffItems(perms, { added: null, removed: [] }).every(i => i.status === 'unchanged')).toBe(true)
  })

  it('groups in a stable order', () => {
    const groups = groupPermissions(permissionDiffItems(perms, null))
    expect(groups.map(g => g.category)).toEqual(['network', 'secret', 'schedule', 'storage'])
  })
})

describe('routes', () => {
  const create: PluginRoute = { base: 'raw', method: 'POST', path: '/v1/videos', upstreamPath: '/videos', model: '/model', text: ['/prompt'], usage: 'perRequest', task: { kind: 'video', create: '/id' } }

  it('uses the server keys', () => {
    expect(routeKey(create)).toBe('route:POST /v1/videos → /videos')
    expect(routeKey({ base: 'openai.chat' })).toBe('route:openai.chat')
    expect(routeKey({ base: 'anthropic.messages', upstreamPath: '/m', auth: 'x-api-key' })).toBe('route:anthropic.messages → /m (x-api-key)')
  })

  it('explains billing and warns when nothing can be moderated', () => {
    expect(describeRoute(create)).toMatchObject({ label: 'POST /v1/videos', detail: '按次计费；审核文本：/prompt；创建「video」任务，创建成功即计费。', warning: undefined })
    expect(describeRoute({ ...create, text: [] }).warning).toContain('无法审核')
    expect(describeRoute({ base: 'raw', method: 'GET', path: '/v1/videos/{id}', upstreamPath: '/videos/{id}', task: { kind: 'video', lookup: 'id' } })).toMatchObject({ detail: '查询「video」任务，只有创建者能访问，不计费。', warning: undefined })
    expect(describeRoute({ ...create, usage: { input: ['/a', '/b'] } }).detail).toContain('按量计费：输入 /a + /b')
  })

  it('merges routes into the diff', () => {
    const items = permissionDiffItems(null, { added: ['route:POST /v1/videos → /videos'], removed: ['route:GET /v1/old → /old'] }, [create, { base: 'openai.chat' }])
    expect(items.map(i => [i.category, i.status])).toEqual([['route', 'added'], ['route', 'unchanged'], ['route', 'removed']])
  })
})

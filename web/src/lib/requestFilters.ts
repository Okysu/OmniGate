import type { LocationQuery } from 'vue-router'
import type { LogsFilter } from './endpoints'
import { queryStr } from './query'
import { INBOUND_LABELS } from './labels'

export const choices: Record<string, [string, Record<string, string>]> = {
  inbound: ['协议', INBOUND_LABELS],
  tier: ['渠道类型', { platform: '平台渠道', own: '自有渠道', shared: '共享渠道' }],
  billing: ['计费方式', { wallet: '钱包扣费', plan: '套餐覆盖', free: '未扣费且无套餐' }],
  stream: ['响应方式', { yes: '流式', no: '非流式' }],
  cache: ['缓存', { hit: '命中缓存', miss: '无缓存读取' }],
  retry: ['路由尝试', { yes: '多次尝试', no: '单次尝试' }],
  fallback: ['模型回退', { yes: '已回退', no: '未回退' }],
  compat: ['协议转换', { yes: '有转换提示', no: '无转换提示' }],
}

export const fields: Record<string, string> = {
  requestId: '请求 ID',
  statusCode: 'HTTP 状态码',
  errorClass: '错误类型',
  keyName: 'API Key 名称',
  path: '请求路径',
  servedModel: '实际服务模型',
  upstreamModel: '上游模型',
  entryNode: '入口节点',
  executionNode: '执行节点',
  requestedEffort: '客户端推理档位',
  upstreamEffort: '上游推理档位',
  minTtft: '最低 TTFT（ms）',
  minDuration: '最低耗时（ms）',
  minInput: '最低输入（含缓存）',
  minOutput: '最低输出 Token',
}

export const advancedKeys = ['keyId', 'affinity', 'client', ...Object.keys(choices), ...Object.keys(fields)]
export const filterKeys = ['model', 'status', 'channelId', 'kind', 'userId', ...advancedKeys]

export function requestFilters(query: LocationQuery, stats = false): LogsFilter {
  const values = Object.fromEntries(filterKeys.map(key => [key, queryStr(query[key]) || undefined]))
  return { ...values, kind: values.kind === 'other' || values.kind === 'all' || values.kind === 'model' ? values.kind : stats ? 'all' : 'model' }
}

export const nodeNames = { classifier: 'LLM 分类', condition: '条件分支', model: '执行模型' }
export const matches = { tools: '声明工具', high: '高推理强度', size: '正文大小至少', contains: '用户文本包含', protocol: '请求协议' }
export const protocols = { 'openai.chat': 'Chat Completions', 'openai.responses': 'Responses', 'anthropic.messages': 'Messages' }
export type NodeKind = keyof typeof nodeNames
export type Match = keyof typeof matches
export interface Branch {
  to: string
  label?: string
  match?: Match
  value?: string
}
export interface WorkflowNode {
  id: string
  kind: NodeKind
  name: string
  model?: string
  branches?: Branch[]
  fallback?: string
}
export interface Workflow {
  entry: string
  policy: 'sticky' | 'dynamic'
  nodes: WorkflowNode[]
}

export function automatic(fast = '', standard = '', advanced = '', agent = false): Workflow {
  return {
    policy: 'sticky',
    entry: agent ? 'gate' : 'difficulty',
    nodes: [
      ...(agent ? [{
        kind: 'condition' as const, id: 'gate', name: '检查请求', fallback: 'difficulty',
        branches: [{ match: 'high' as const, to: 'expert' }, { match: 'size' as const, value: '128', to: 'expert' }],
      }] : []),
      {
        kind: 'classifier', id: 'difficulty', name: '判断任务难度', model: fast,
        branches: [
          { label: '轻量任务，如事实问答、翻译、润色或提取信息', to: 'quick' },
          { label: '常规任务，如代码实现、文档整理或多步工具调用', to: 'standard' },
          { label: '复杂任务，如架构设计、跨文件排错、数学推导或权衡多个方案', to: 'expert' },
        ],
        fallback: 'standard',
      },
      { kind: 'model', id: 'quick', name: '快速响应', model: fast },
      { kind: 'model', id: 'standard', name: '日常处理', model: standard },
      { kind: 'model', id: 'expert', name: '深度推理', model: advanced },
    ],
  }
}

export function branchTitle(b: Branch) {
  if (!b.match) return b.label || '待填写分类'
  if (b.match === 'protocol') return protocols[b.value as keyof typeof protocols] ?? '选择协议'
  if (b.match === 'size') return `正文 ≥ ${b.value || '…'} KiB`
  if (b.match === 'contains') return `包含「${b.value || '…'}」`
  return matches[b.match]
}

export function defaultBranch(match: Match, to = ''): Branch {
  if (match === 'protocol') return { match, value: 'openai.responses', to }
  if (match === 'size') return { match, value: '128', to }
  if (match === 'contains') return { match, value: '', to }
  return { match, to }
}

export function outputs(n: WorkflowNode): Branch[] {
  return n.kind === 'model' ? [] : [...(n.branches ?? []), { label: '默认分支', to: n.fallback ?? '' }]
}

// Every new edge must point away from the node and all of its ancestors.
export function destinations(g: Workflow, id: string) {
  const blocked = new Set([id])
  for (let i = 0; i < g.nodes.length; i++) {
    const size = blocked.size
    for (const n of g.nodes) {
      if (outputs(n).some(b => blocked.has(b.to))) blocked.add(n.id)
    }
    if (size === blocked.size) break
  }
  return g.nodes.filter(n => !blocked.has(n.id))
}

export function connect(g: Workflow, id: string, index: number, to: string) {
  const node = g.nodes.find(n => n.id === id)
  if (!node?.branches || !destinations(g, id).some(n => n.id === to)) return false
  const branch = node.branches[index]
  if (branch) branch.to = to
  else if (index === node.branches.length) node.fallback = to
  else return false
  return true
}

export interface Port { from: string, port: number }
export function addNode(g: Workflow, kind: NodeKind, insert?: Port) {
  if (g.nodes.length >= 16) return
  let i = 1
  while (g.nodes.some(n => n.id === `node-${i}`)) i++
  const n: WorkflowNode = { id: `node-${i}`, name: `${nodeNames[kind]} ${i}`, kind }
  if (kind !== 'condition') n.model = ''
  if (kind !== 'model') {
    n.branches = [kind === 'condition' ? defaultBranch('tools') : { label: '', to: '' }]
    n.fallback = ''
  }
  // Inserting a decision keeps the old destination as its default branch.
  const parent = g.nodes.find(x => x.id === insert?.from)
  if (insert && parent && kind !== 'model') n.fallback = outputs(parent)[insert.port]?.to ?? ''
  g.nodes.push(n)
  if (insert) connect(g, insert.from, insert.port, n.id)
  return n.id
}

export function removeNode(g: Workflow, id: string) {
  if (g.nodes.length < 2) return
  g.nodes = g.nodes.filter(n => n.id !== id)
  if (id === g.entry) g.entry = ''
  for (const n of g.nodes) {
    if (n.fallback === id) n.fallback = ''
    for (const b of n.branches ?? []) if (b.to === id) b.to = ''
  }
}

export function workflowStats(g: Workflow) {
  const nodes = new Map(g.nodes.map(n => [n.id, n]))
  const depth = new Map<string, number>()
  let issue = ''
  function visit(id: string): number {
    const n = nodes.get(id)
    if (!n) { issue = '请选择入口并连接所有分支。'; return 0 }
    const d = depth.get(id)
    if (d !== undefined) {
      if (d < 0) issue = '节点不能循环连接。'
      return d
    }
    depth.set(id, -1)
    const max = Math.max(0, ...outputs(n).map(b => visit(b.to))) + Number(n.kind === 'classifier')
    depth.set(id, max)
    return max
  }
  const calls = visit(g.entry)
  const unused = g.nodes.find(n => !depth.has(n.id))
  if (!issue && unused) issue = `入口无法到达「${unused.name}」，请连接或移除。`
  if (!issue && calls > 3) issue = '单条路径最多调用 3 次分类模型。'
  return { calls, issue }
}

export function workflowError(g: Workflow | undefined, models: string[]) {
  if (!g || !['sticky', 'dynamic'].includes(g.policy) || !g.nodes.length || g.nodes.length > 16) return '请配置会话策略和 1 至 16 个节点。'
  const ids = new Set<string>()
  for (const n of g.nodes) {
    if (!/^[a-z][a-z0-9._-]{0,63}$/.test(n.id) || ids.has(n.id) || !n.name.trim() || n.name.length > 40) return '请检查节点名称和 ID。'
    ids.add(n.id)
    if (n.kind !== 'condition' && (!n.model || !models.includes(n.model))) return `请给「${n.name}」选择可用模型。`
    if (n.kind === 'model') continue
    if (!n.branches?.length || n.branches.length > 8) return '每个判断节点需要 1 至 8 个分支。'
    const seen = new Set<string>()
    for (const b of n.branches) {
      if (n.kind === 'classifier') {
        if (!b.label?.trim() || b.label.length > 240) return `请填写「${n.name}」的分类描述。`
      }
      else if (!b.match || !(b.match in matches)
        || (b.match === 'size' && (!/^[1-9]\d*$/.test(b.value ?? '') || Number(b.value) > 65536))
        || (b.match === 'contains' && (!b.value?.trim() || b.value.length > 128))
        || (b.match === 'protocol' && !Object.hasOwn(protocols, b.value ?? ''))) return `请检查「${n.name}」的条件。`
      const key = JSON.stringify([b.match, b.value?.trim(), b.label?.trim()])
      if (seen.has(key)) return `「${n.name}」有重复的分支。`
      seen.add(key)
    }
  }
  return workflowStats(g).issue
}

export interface Trial {
  text: string
  tools: boolean
  high: boolean
  size: number
  protocol: string
  choices: Map<string, number>
}

// Deliberately offline. Classifier output is supplied by the person trying
// the workflow, never guessed from keywords or sent to an upstream here.
export function traceWorkflow(g: Workflow, s: Trial) {
  const path: { node: WorkflowNode, port: number }[] = []
  let id = g.entry
  const text = [...s.text].slice(0, 2048).join('')
  while (id && path.length < g.nodes.length) {
    const n = g.nodes.find(x => x.id === id)
    if (!n || path.some(step => step.node.id === id)) break
    if (n.kind === 'model') { path.push({ node: n, port: -1 }); break }
    const branches = n.branches ?? []
    let port = -1
    if (n.kind === 'classifier') {
      if (text.trim()) port = s.choices.get(id) ?? -1
    }
    else {
      port = branches.findIndex(b => {
        switch (b.match) {
          case 'tools': return s.tools
          case 'high': return s.high
          case 'contains': return !!b.value && text.includes(b.value)
          case 'size': return s.size >= Number(b.value)
          case 'protocol': return s.protocol === b.value
          default: return false
        }
      })
    }
    if (!branches[port]) port = branches.length
    path.push({ node: n, port })
    id = branches[port]?.to ?? n.fallback ?? ''
  }
  return path
}

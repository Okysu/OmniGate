import type { Trial } from './modelWorkflow'
import { describe, expect, it } from 'vitest'
import { ref } from 'vue'
import { useRouteEditor } from '@/views/model-routes/useRouteEditor'
import { workflowLayout } from '@/views/model-routes/workflowLayout'
import { presets, routeError, workflowRoute } from './modelRoutes'
import { addNode, automatic, connect, destinations, outputs, removeNode, traceWorkflow, workflowError, workflowStats } from './modelWorkflow'

const catalog = ['fast', 'sol', 'strong']
function trial(): Trial {
  return { text: 'normal', protocol: 'openai.chat', size: 64, high: false, tools: false, choices: new Map() }
}
describe('visual workflows', () => {
  it('routes local and simulated classifier steps without a network call', () => {
    const graph = automatic('fast', 'sol', 'strong', true)
    const input = trial()
    const selected = () => traceWorkflow(graph, input).map(step => step.node.id)
    expect(selected()).toEqual(['gate', 'difficulty', 'standard'])
    input.choices.set('difficulty', 2)
    expect(selected()).toEqual(['gate', 'difficulty', 'expert'])
    input.text = ''
    expect(selected()).toEqual(['gate', 'difficulty', 'standard'])
    input.size = 128
    expect(selected()).toEqual(['gate', 'expert'])
    input.size = 127
    input.high = true
    expect(selected()).toEqual(['gate', 'expert'])
    expect(workflowStats(graph)).toEqual({ issue: '', calls: 1 })
    expect(workflowError(graph, catalog)).toBe('')
    expect(workflowError(graph, ['fast', 'strong'])).toContain('日常处理')
    expect(workflowError(graph, ['sol', 'strong'])).toContain('判断任务难度')
  })

  it('connects a classifier to another decision without allowing a cycle or silently rerouting deleted branches', () => {
    const g = automatic(...catalog)
    const id = addNode(g, 'condition')!
    expect(connect(g, 'difficulty', 0, id)).toBe(true)
    expect(connect(g, id, 0, 'difficulty')).toBe(false)
    expect(connect(g, id, 1, 'quick')).toBe(true)
    expect(connect(g, id, 0, 'expert')).toBe(true)
    expect(workflowError(g, catalog)).toBe('')
    expect(destinations(g, id).map(n => n.id)).not.toContain('difficulty')
    const s = trial()
    s.choices.set('difficulty', 0)
    s.tools = true
    expect(traceWorkflow(g, s).at(-1)?.node.model).toBe('strong')
    removeNode(g, id)
    expect(outputs(g.nodes[0]!)[0]?.to).toBe('')
    expect(workflowStats(g).issue).toContain('连接')
    expect(connect(g, 'difficulty', 0, 'quick')).toBe(true)
    expect(workflowStats(g).issue).toBe('')
    g.nodes[0]!.fallback = 'difficulty'
    expect(workflowStats(g).issue).toContain('循环')
  })

  it('counts the longest paid path, not all classifier nodes', () => {
    const g = automatic(...catalog)
    for (let i = 0; i < 3; i++) {
      const prev = g.entry
      g.entry = addNode(g, 'classifier')!
      const n = g.nodes.at(-1)!
      n.model = 'fast'
      n.branches = [{ label: 'check', to: 'expert' }]
      n.fallback = prev
      expect(workflowStats(g).calls).toBe(i + 2)
    }
    expect(workflowError(g, catalog)).toContain('最多')
    expect(workflowError(automatic(), catalog)).toBeTruthy()
    expect(routeError(workflowRoute(), [], [])).toBeTruthy()
  })

  it('inserts a decision with the original destination preserved as fallback', () => {
    const graph = automatic(...catalog)
    const id = addNode(graph, 'condition', { from: 'difficulty', port: 1 })!
    expect(graph.nodes[0]?.branches?.[1]?.to).toBe(id)
    expect(graph.nodes.at(-1)?.fallback).toBe('standard')
    expect(connect(graph, id, 0, 'expert')).toBe(true)
    expect(workflowError(graph, catalog)).toBe('')
  })

  it('keeps shared children to the right of every parent and avoids overlap', () => {
    const g = automatic('fast', 'sol', 'strong', true)
    const { items, lines } = workflowLayout(g)
    expect(lines.length).toBe(7)
    for (const line of lines) {
      const src = items.find(i => i.n.id === line.from)!
      const dest = items.find(i => i.n.id === line.to)!
      expect(src.x).toBeLessThan(dest.x)
    }
    for (const a of items) {
      for (const b of items) {
        if (a !== b && a.x === b.x) expect(a.y + a.h <= b.y || b.y + b.h <= a.y).toBe(true)
      }
    }
  })

  it('isolates draft edits from saved routes and keeps separate drafts on mode switches', () => {
    const editor = useRouteEditor(ref(false))
    const template = presets(['deepseek-flash', 'gpt-6.2-sol', 'gpt-6.3-astra'])[0]!
    editor.edit(template)
    editor.draft.value.workflow!.nodes[0]!.branches![0]!.label = 'new'
    expect(template.workflow!.nodes[0]!.branches![0]!.label).not.toBe('new')
    editor.setMode('sticky')
    expect(editor.draft.value.workflow).toBeUndefined()
    editor.draft.value.alias = 'changed'
    editor.setMode('workflow')
    expect(editor.draft.value.alias).toBe('changed')
    expect(editor.draft.value.workflow!.nodes[0]!.branches![0]!.label).toBe('new')
    editor.edit()
    expect(editor.draft.value.workflow!.nodes[0]?.model).toBe('')
  })
})

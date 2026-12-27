import { expect, it } from 'vitest'
import { ref } from 'vue'
import { emptyRoute } from '@/lib/modelRoutes'
import { useRouteEditor } from './useRouteEditor'

const route = { ...emptyRoute(), alias: 'auto', primary: 'sol', advanced: 'astra', tools: true }

it('blocks all editor entry points while a row save is pending', () => {
  const saving = ref(true)
  const editor = useRouteEditor(saving)
  editor.edit(route, 0)
  editor.edit(route)
  editor.edit()
  expect(editor.opened.value).toBe(false)
  expect(editor.editing.value).toBe(-1)
  expect(editor.draft.value.alias).toBe('')

  saving.value = false
  editor.edit(route, 0)
  expect(editor.opened.value).toBe(true)
  editor.draft.value.alias = 'edited'
  saving.value = true
  editor.edit({ ...route, alias: 'other' }, 1)
  expect(editor.draft.value.alias).toBe('edited')
  expect(editor.editing.value).toBe(0)
  expect(route.alias).toBe('auto')
})

it('clears hidden conditions in fixed mode and only keeps an explicitly enabled alternate', () => {
  const editor = useRouteEditor(ref(false))
  editor.edit(route)
  editor.setAlternate(true)
  editor.setMode('priority')
  expect(editor.targets.value).toEqual(['primary', 'advanced'])
  expect(editor.draft.value).toMatchObject({ tools: false, highReasoning: false, thresholdKiB: 0, advanced: 'astra' })
  editor.setAlternate(false)
  expect(editor.targets.value).toEqual(['primary'])
  expect(editor.draft.value.advanced).toBe('')
  editor.setMode('upgrade')
  expect(editor.draft.value.highReasoning).toBe(true)
  expect(editor.targets.value).toEqual(['primary', 'advanced'])
})

import type { Ref } from 'vue'
import type { ModelRoute, RouteMode } from '@/lib/modelRoutes'
import { computed, ref } from 'vue'
import { emptyRoute, workflowRoute } from '@/lib/modelRoutes'

export function useRouteEditor(saving: Readonly<Ref<boolean>>) {
  const opened = ref(false)
  const editing = ref(-1)
  const draft = ref(emptyRoute())
  const targets = computed(() => draft.value.mode !== 'priority' || draft.value.allowAlternate
    ? ['primary', 'advanced'] as const
    : ['primary'] as const)

  let alternate: ModelRoute | undefined
  function edit(route: ModelRoute = workflowRoute(), index = -1) {
    // A pending row toggle also saves the entire list and closes the sheet.
    if (saving.value) return
    alternate = undefined
    draft.value = JSON.parse(JSON.stringify(route)) as ModelRoute
    editing.value = index
    opened.value = true
  }

  function setMode(mode: RouteMode | '') {
    if (!mode || mode === draft.value.mode) return
    const r = draft.value
    if (mode === 'workflow' || r.mode === 'workflow') {
      const next = alternate ?? (mode === 'workflow' ? workflowRoute() : emptyRoute())
      alternate = r
      draft.value = { ...next, alias: r.alias, description: r.description, enabled: r.enabled }
      return
    }
    if (mode === 'priority') {
      r.thresholdKiB = 0
      r.tools = r.highReasoning = false
      if (!r.allowAlternate) r.advanced = ''
    }
    else if (r.mode === 'priority') {
      r.highReasoning = true
    }
    r.mode = mode
  }

  function setAlternate(value: boolean) {
    draft.value.allowAlternate = value
    if (!value && draft.value.mode === 'priority') draft.value.advanced = ''
  }

  return { opened, editing, draft, targets, edit, setMode, setAlternate }
}

<script setup lang="ts">
import type { Component } from 'vue'
import { computed, onMounted, ref, watch } from 'vue'
import { Check, Plus } from '@lucide/vue'
import { Checkbox } from '@/components/ui/checkbox'
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import FilterPill from './FilterPill.vue'

export interface FilterOption {
  value: string
  label: string
  hint?: string
  /** Heading; options of one group must be adjacent. */
  group?: string
}

/** Pick one value (string) or several (array) from a searchable list. */
const props = withDefaults(defineProps<{
  label: string
  options: FilterOption[]
  icon?: Component
  /** The value that means "not filtered". */
  none?: string
  required?: boolean
  /** Accept text that is not in the list. */
  allowCustom?: boolean
  /** Open right away, for a filter just added from the menu. */
  defaultOpen?: boolean
}>(), { icon: undefined, none: '', required: false, allowCustom: false, defaultOpen: false })
const model = defineModel<string | string[]>({ required: true })
const emit = defineEmits<{ closed: [] }>()

const MAX = 200
const open = ref(false)
const query = ref('')
onMounted(() => {
  if (props.defaultOpen)
    open.value = true
})
watch(open, (v) => {
  if (!v) {
    query.value = ''
    emit('closed')
  }
})

const multiple = computed(() => Array.isArray(model.value))
const chosen = computed(() => (Array.isArray(model.value) ? model.value : model.value === props.none && !props.required ? [] : [model.value]))
const labelOf = (v: string) => props.options.find(o => o.value === v)?.label ?? (v.length > 24 ? `${v.slice(0, 8)}…` : v)
const text = computed(() => {
  const [first, ...rest] = chosen.value
  return first === undefined ? '' : rest.length ? `${labelOf(first)} 等 ${chosen.value.length} 项` : labelOf(first)
})
const searchable = computed(() => props.allowCustom || props.options.length > 8)
const q = computed(() => query.value.trim())
const matches = computed(() => {
  const s = q.value.toLowerCase()
  return props.options.filter(o => !s || `${o.label} ${o.value} ${o.hint ?? ''}`.toLowerCase().includes(s))
})
const groups = computed(() => {
  const out: { heading?: string, items: FilterOption[] }[] = []
  for (const o of matches.value.slice(0, MAX)) {
    const last = out[out.length - 1]
    if (last && last.heading === o.group)
      last.items.push(o)
    else
      out.push({ heading: o.group, items: [o] })
  }
  return out
})
const custom = computed(() => props.allowCustom && q.value !== '' && !props.options.some(o => o.value === q.value))

function pick(value: string) {
  if (Array.isArray(model.value)) {
    model.value = model.value.includes(value) ? model.value.filter(v => v !== value) : [...model.value, value]
    return
  }
  model.value = value === model.value && !props.required ? props.none : value
  open.value = false
}
function clear() {
  model.value = multiple.value ? [] : props.none
}
</script>

<template>
  <FilterPill v-model:open="open" :label="label" :value="text" :icon="icon" :required="required" @clear="clear">
    <Command class="bg-transparent" :model-value="''">
      <CommandInput v-if="searchable" :placeholder="allowCustom ? `输入或选择${label}` : `搜索${label}`" @update:model-value="(v: string) => (query = v)" />
      <CommandList class="max-h-72">
        <CommandGroup v-if="custom">
          <CommandItem :key="q" :value="`custom:${q}`" class="[&>svg:last-child]:hidden" @select.prevent="pick(q)">
            <Plus />
            <span class="truncate">使用「{{ q }}」</span>
          </CommandItem>
        </CommandGroup>
        <CommandGroup v-for="(g, i) in groups" :key="g.heading ?? i" :heading="g.heading">
          <CommandItem
            v-for="o in g.items" :key="o.value" :value="o.value" :keep-search="multiple"
            class="min-h-8 [&>svg:last-child]:hidden" :aria-checked="chosen.includes(o.value)" @select.prevent="pick(o.value)"
          >
            <Checkbox v-if="multiple" :model-value="chosen.includes(o.value)" class="pointer-events-none" tabindex="-1" aria-hidden="true" />
            <span class="min-w-0 flex-1 truncate" :title="o.label">{{ o.label }}</span>
            <!-- Matched by the search box, never shown. -->
            <span v-if="o.value !== o.label" class="hidden">{{ o.value }}</span>
            <span v-if="o.hint" class="text-muted-foreground shrink-0 text-xs tabular-nums">{{ o.hint }}</span>
            <Check v-if="!multiple && chosen.includes(o.value)" class="text-action!" />
          </CommandItem>
        </CommandGroup>
        <p v-if="!matches.length && !custom" class="text-muted-foreground py-6 text-center text-sm">
          没有可选项
        </p>
        <p v-if="matches.length > MAX" class="text-muted-foreground px-3 py-2 text-xs">
          还有 {{ matches.length - MAX }} 项，输入关键词缩小范围
        </p>
      </CommandList>
    </Command>
  </FilterPill>
</template>

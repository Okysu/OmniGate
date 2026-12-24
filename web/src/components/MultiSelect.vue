<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronDown, Plus, X } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'

export interface MultiSelectOption {
  value: string
  label: string
  hint?: string
}

const props = withDefaults(defineProps<{
  options: MultiSelectOption[]
  placeholder?: string
  /** Shown when nothing is selected, in the trigger. */
  emptyLabel?: string
  /** Let the user add values that are not in `options`. */
  allowCustom?: boolean
  loading?: boolean
  disabled?: boolean
  maxVisibleTags?: number
  /** Keep filter toolbars one line tall. */
  compact?: boolean
  id?: string
}>(), {
  placeholder: '搜索…',
  emptyLabel: '未选择',
  allowCustom: false,
  loading: false,
  disabled: false,
  maxVisibleTags: undefined,
  id: undefined,
})

const model = defineModel<string[]>({ required: true })
const open = ref(false)
const query = ref('')
watch(open, (v) => {
  if (!v)
    query.value = ''
})

const labelOf = computed(() => new Map(props.options.map(o => [o.value, o.label])))
const selected = computed(() => new Set(model.value))
const selectedLabels = computed(() => model.value.map(v => labelOf.value.get(v) ?? v))
const expanded = ref(false)
const visibleTags = computed(() => expanded.value || props.maxVisibleTags == null ? model.value : model.value.slice(0, props.maxVisibleTags))

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  const list = q
    ? props.options.filter(o => o.label.toLowerCase().includes(q) || o.value.toLowerCase().includes(q) || o.hint?.toLowerCase().includes(q))
    : props.options
  return list.slice(0, 200)
})

const canAddCustom = computed(() => {
  const q = query.value.trim()
  return props.allowCustom && q !== '' && !labelOf.value.has(q) && !selected.value.has(q)
})

function addCustom() {
  const q = query.value.trim()
  if (q && !selected.value.has(q))
    model.value = [...model.value, q]
}

function remove(value: string) {
  model.value = model.value.filter(v => v !== value)
}
</script>

<template>
  <div :class="compact ? 'relative min-w-0' : 'space-y-2'">
    <Popover v-model:open="open">
      <PopoverTrigger as-child>
        <Button
          :id="id" type="button" variant="outline" class="w-full justify-between font-normal" :disabled="disabled"
          :class="compact && ['gap-1.5 pr-2 pl-2.5', model.length && 'pr-9']"
          :title="compact && model.length ? selectedLabels.join('、') : undefined"
        >
          <template v-if="compact">
            <span class="min-w-0 flex-1 truncate text-left">{{ selectedLabels[0] ?? emptyLabel }}</span>
            <Badge v-if="model.length > 1" variant="secondary" class="h-5 px-1.5 tabular-nums">
              +{{ model.length - 1 }}
            </Badge>
          </template>
          <span v-else :class="model.length ? '' : 'text-muted-foreground'">
            {{ model.length ? `已选 ${model.length} 项` : emptyLabel }}
          </span>
          <ChevronDown v-if="!compact || !model.length" class="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" class="w-(--reka-popover-trigger-width) min-w-64 gap-0 p-0">
        <Command multiple :model-value="model" class="bg-transparent" @update:model-value="(v) => (model = v as string[])">
          <CommandInput :placeholder="placeholder" @update:model-value="(v: string) => (query = v)" />
          <CommandList class="mt-1 max-h-[min(16rem,calc(var(--reka-popover-content-available-height)-6rem))]">
            <p v-if="loading" class="text-muted-foreground flex items-center justify-center gap-2 py-4 text-xs">
              <Spinner />
              加载中…
            </p>
            <CommandGroup v-else>
              <CommandItem v-if="canAddCustom" :key="`custom:${query}`" :value="`custom:${query}`" keep-search class="[&>svg:last-child]:hidden" @select.prevent="addCustom">
                <Plus />
                添加「{{ query.trim() }}」
              </CommandItem>
              <CommandItem v-for="o in filtered" :key="o.value" :value="o.value" keep-search class="[&>svg:last-child]:hidden">
                <Checkbox :model-value="selected.has(o.value)" class="pointer-events-none" tabindex="-1" aria-hidden="true" />
                <span class="min-w-0 flex-1">
                  <span class="block truncate">{{ o.label }}</span>
                  <span v-if="o.hint" class="text-muted-foreground block truncate text-xs">{{ o.hint }}</span>
                  <!-- Matched by the search box, never shown. -->
                  <span v-if="o.value !== o.label" class="hidden">{{ o.value }}</span>
                </span>
              </CommandItem>
              <p v-if="filtered.length === 0 && !canAddCustom" class="text-muted-foreground py-4 text-center text-xs">
                没有可选项
              </p>
            </CommandGroup>
          </CommandList>
        </Command>
        <div v-if="model.length" class="flex items-center justify-between border-t px-3 py-2">
          <span class="text-muted-foreground text-xs">已选 {{ model.length }} 项</span>
          <Button type="button" variant="ghost" size="xs" @click="model = []">
            清空选择
          </Button>
        </div>
      </PopoverContent>
    </Popover>
    <Button
      v-if="compact && model.length" type="button" variant="ghost" size="icon-xs" :disabled="disabled"
      class="text-muted-foreground absolute top-1/2 right-1.5 -translate-y-1/2"
      :aria-label="`清空选择（${emptyLabel}）`" @click="model = []"
    >
      <X />
    </Button>
    <div v-if="!compact && model.length" class="flex flex-wrap gap-1.5">
      <Badge v-for="v in visibleTags" :key="v" variant="secondary" class="h-6 max-w-full gap-1 pr-1">
        <span class="truncate">{{ labelOf.get(v) ?? v }}</span>
        <Button type="button" variant="ghost" size="icon-xs" class="size-4 rounded-sm" :aria-label="`移除 ${labelOf.get(v) ?? v}`" :disabled="disabled" @click="remove(v)">
          <X />
        </Button>
      </Badge>
      <Button
        v-if="maxVisibleTags != null && model.length > maxVisibleTags"
        type="button"
        variant="ghost"
        size="xs"
        class="h-6"
        :aria-expanded="expanded"
        @click="expanded = !expanded"
      >
        {{ expanded ? '收起' : `另 ${model.length - maxVisibleTags} 项` }}
      </Button>
    </div>
  </div>
</template>

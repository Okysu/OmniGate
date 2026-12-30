<script setup lang="ts">
import type { Component } from 'vue'
import { Plus, X } from '@lucide/vue'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

/**
 * One filter as a pill. Unset: dashed, only its name. Set: solid, "name  value" with a
 * clear button. The editor opens below it.
 */
withDefaults(defineProps<{
  label: string
  /** What is filtered on, in words; empty = not set. */
  value?: string
  icon?: Component
  /** Always has a value (e.g. a time range): no plus sign, no clear button. */
  required?: boolean
  contentClass?: string
}>(), { value: '', icon: undefined, required: false, contentClass: 'w-60 gap-0 p-0' })
const open = defineModel<boolean>('open', { default: false })
defineEmits<{ clear: [] }>()
</script>

<template>
  <div
    class="bg-background focus-within:ring-ring/50 inline-flex h-8 max-w-full min-w-0 items-center rounded-full border text-sm transition-colors focus-within:ring-2"
    :class="[value && !required ? 'border-action/40 bg-action/7' : value ? '' : 'border-dashed', open ? 'border-action' : 'hover:border-foreground/25']"
    :data-active="value ? '' : undefined"
  >
    <Popover v-model:open="open">
      <PopoverTrigger
        class="flex h-full min-w-0 items-center gap-1.5 rounded-full pl-3 outline-none"
        :class="value && !required ? 'pr-1' : 'pr-3'"
        :aria-label="value ? `${label}：${value}` : `按${label}筛选`"
      >
        <component :is="icon" v-if="icon" class="text-muted-foreground size-3.5 shrink-0" aria-hidden="true" />
        <Plus v-else-if="!value" class="text-muted-foreground size-3.5 shrink-0" aria-hidden="true" />
        <span v-if="!(required && value)" class="shrink-0" :class="value ? 'text-muted-foreground' : ''">{{ label }}</span>
        <span v-if="value" class="max-w-48 truncate font-medium">{{ value }}</span>
      </PopoverTrigger>
      <PopoverContent align="start" :class="contentClass">
        <slot />
      </PopoverContent>
    </Popover>
    <button
      v-if="value && !required" type="button"
      class="text-muted-foreground hover:text-foreground mr-1 flex size-6 shrink-0 items-center justify-center rounded-full outline-none"
      :aria-label="`清除${label}`" @click="$emit('clear')"
    >
      <X class="size-3.5" aria-hidden="true" />
    </button>
  </div>
</template>

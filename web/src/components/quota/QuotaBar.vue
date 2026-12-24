<script setup lang="ts">
import type { UsageLevel } from '@/lib/quota'
import { computed } from 'vue'
import { Progress } from '@/components/ui/progress'
import { cn } from '@/lib/utils'

const props = withDefaults(defineProps<{
  /** used / limit (values above 1 are clamped). */
  ratio: number
  level?: UsageLevel
  /** Accessible name, e.g. the rule title. */
  label?: string
  size?: 'sm' | 'md'
  class?: string
}>(), { level: 'ok', label: undefined, size: 'md', class: undefined })

const pct = computed(() => Math.round(Math.min(1, Math.max(0, props.ratio)) * 1000) / 10)
const fill = computed(() => {
  if (props.level === 'exceeded')
    return '*:data-[slot=progress-indicator]:bg-destructive'
  if (props.level === 'warn')
    return '*:data-[slot=progress-indicator]:bg-amber-500 dark:*:data-[slot=progress-indicator]:bg-amber-400'
  return '*:data-[slot=progress-indicator]:bg-action'
})
const track = computed(() => ({
  ok: 'bg-action/12',
  warn: 'bg-amber-500/15',
  exceeded: 'bg-destructive/12',
}[props.level]))
</script>

<template>
  <Progress
    :model-value="pct"
    :aria-label="label"
    :class="cn('*:data-[slot=progress-indicator]:rounded-full *:data-[slot=progress-indicator]:duration-300', track, fill, size === 'sm' ? 'h-1.5' : 'h-2', props.class)"
  />
</template>

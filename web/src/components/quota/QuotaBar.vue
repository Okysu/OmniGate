<script setup lang="ts">
import { computed } from 'vue'
import { remainingText } from '@/lib/quota'
import { cn } from '@/lib/utils'

/**
 * The one quota bar of the console. It always shows what is LEFT: full at the start of
 * a window, empty when used up, in one colour. Never pass a used ratio.
 */
const props = withDefaults(defineProps<{
  /** remaining / limit, 0–1. */
  remaining: number
  /** Accessible name, e.g. the rule title. */
  label: string
  size?: 'sm' | 'md'
  class?: string
}>(), { size: 'md', class: undefined })

const pct = computed(() => Math.min(1, Math.max(0, props.remaining)) * 100)
</script>

<template>
  <div
    role="meter" data-slot="quota-bar" :aria-label="label" aria-valuemin="0" aria-valuemax="100"
    :aria-valuenow="Math.floor(pct)" :aria-valuetext="remainingText(remaining)"
    :class="cn('bg-foreground/8 w-full overflow-hidden rounded-full', size === 'sm' ? 'h-1.5' : 'h-2', props.class)"
  >
    <!-- A sliver stays visible while anything is left. -->
    <div v-if="pct > 0" class="bg-action h-full rounded-full transition-[width] duration-300" :style="{ width: `${Math.max(2, pct)}%` }" />
  </div>
</template>

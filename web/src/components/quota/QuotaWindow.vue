<script setup lang="ts">
import type { UsageLevel } from '@/lib/quota'
import { computed } from 'vue'
import { CircleAlert } from '@lucide/vue'
import { percentText } from '@/lib/limits'
import QuotaBar from './QuotaBar.vue'

/**
 * One quota window: name and percentage, a thin bar, "used / limit" and a
 * note below (reset time). `ratio` null = unlimited (no bar or percentage).
 */
const props = withDefaults(defineProps<{
  title: string
  used: string
  limit: string
  unit?: string
  ratio: number | null
  level?: UsageLevel
  /** Accessible name of the bar; defaults to the title. */
  barLabel?: string
  /** Exact amounts on hover. */
  usageTitle?: string
}>(), { unit: '', level: 'ok', barLabel: undefined, usageTitle: undefined })

const percentClass = computed(() => ({
  ok: '',
  warn: 'text-amber-700 dark:text-amber-400',
  exceeded: 'text-destructive',
}[props.level]))
</script>

<template>
  <div class="min-w-0 space-y-2 text-sm">
    <div class="flex items-baseline justify-between gap-2">
      <span class="text-muted-foreground flex min-w-0 items-center gap-1">
        <CircleAlert v-if="level === 'exceeded'" class="text-destructive size-3.5 shrink-0" aria-hidden="true" />
        <span class="truncate" :title="title">{{ title }}</span>
      </span>
      <span v-if="ratio !== null" class="shrink-0 font-semibold tabular-nums" :class="percentClass">
        {{ percentText(ratio) }}
      </span>
    </div>
    <QuotaBar v-if="ratio !== null" :ratio="ratio" :level="level" :label="barLabel ?? title" />
    <div class="space-y-0.5">
      <p class="tabular-nums" :title="usageTitle">
        <span class="font-semibold">{{ used }}</span>
        <span class="text-muted-foreground"> / {{ limit }}<template v-if="unit">{{ ` ${unit}` }}</template></span>
      </p>
      <div class="text-muted-foreground text-[13px]">
        <slot />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ResetInfo } from '@/lib/quota'
import { remainingText } from '@/lib/quota'
import QuotaBar from './QuotaBar.vue'

/** What is left of one quota, and when it comes back. Used for every plan rule and spend limit. */
withDefaults(defineProps<{
  title: string
  /** remaining / limit, 0–1. */
  remaining: number
  /** Formatted amounts: "$0.81" of "$2.00". */
  left: string
  total: string
  reset?: ResetInfo | null
  size?: 'sm' | 'md'
}>(), { reset: null, size: 'md' })
</script>

<template>
  <div class="min-w-0" :class="size === 'sm' ? 'space-y-1.5 text-xs' : 'space-y-2 text-sm'" :data-exhausted="remaining <= 0 ? '' : undefined">
    <div class="flex items-baseline justify-between gap-3">
      <span class="truncate font-medium" :title="title">{{ title }}</span>
      <span class="shrink-0 font-semibold tabular-nums" :class="remaining <= 0 ? 'text-destructive' : ''">{{ remainingText(remaining) }}</span>
    </div>
    <QuotaBar :remaining="remaining" :label="title" :size="size" />
    <div class="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 tabular-nums">
      <span class="text-muted-foreground">{{ left }} / {{ total }}</span>
      <span v-if="reset" :title="reset.title">
        {{ reset.text }}<span v-if="reset.hint" class="text-muted-foreground">（{{ reset.hint }}）</span>
      </span>
    </div>
    <slot />
  </div>
</template>

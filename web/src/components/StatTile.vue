<script setup lang="ts">
import { Skeleton } from '@/components/ui/skeleton'

defineProps<{
  label: string
  value: string
  hint?: string
  loading?: boolean
  /** Full-precision value shown on hover (e.g. exact money). */
  title?: string
  /** Hover text for the hint line (e.g. its exact money amounts). */
  hintTitle?: string
}>()
</script>

<template>
  <div class="flex min-w-0 flex-col gap-1.5 border-r border-b p-4 sm:px-5">
    <div class="text-muted-foreground flex items-center justify-between gap-2 text-[13px]">
      <span class="truncate">{{ label }}</span>
    </div>
    <Skeleton v-if="loading" class="h-8 w-24" />
    <p v-else class="truncate text-xl leading-tight font-semibold tabular-nums" :title="title ?? value">
      {{ value }}
    </p>
    <p v-if="hint" class="text-muted-foreground truncate text-xs" :title="hintTitle ?? hint">
      {{ hint }}
    </p>
  </div>
</template>

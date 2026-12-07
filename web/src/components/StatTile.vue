<script setup lang="ts">
import type { Component } from 'vue'
import { Skeleton } from '@/components/ui/skeleton'

defineProps<{
  label: string
  value: string
  hint?: string
  icon?: Component
  loading?: boolean
  /** Full-precision value shown on hover (e.g. exact money). */
  title?: string
  /** Hover text for the hint line (e.g. its exact money amounts). */
  hintTitle?: string
}>()
</script>

<template>
  <div class="surface-card-highlight bg-card text-card-foreground border-border flex min-w-0 flex-col gap-2 rounded-xl border p-4 sm:p-5">
    <div class="text-muted-foreground flex items-center justify-between gap-2 text-[13px] font-medium">
      <span class="truncate">{{ label }}</span>
      <component :is="icon" v-if="icon" class="text-muted-foreground/75 size-4 shrink-0" aria-hidden="true" />
    </div>
    <Skeleton v-if="loading" class="h-8 w-24" />
    <p v-else class="truncate text-2xl leading-none font-semibold tracking-tight tabular-nums sm:text-[26px]" :title="title ?? value">
      {{ value }}
    </p>
    <p v-if="hint" class="text-muted-foreground truncate text-xs" :title="hintTitle ?? hint">
      {{ hint }}
    </p>
  </div>
</template>

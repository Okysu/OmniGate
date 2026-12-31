<script setup lang="ts">
import { HEAT_EMPTY_CLASS, HEAT_LEVELS } from '@/lib/plazaHealth'

/** Colour key of the health strips, once per catalog. */
</script>

<template>
  <div class="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs" data-testid="health-legend">
    <span>近 2 小时可用情况，每格 5 分钟，只统计平台渠道</span>
    <span class="flex items-center gap-1.5">
      差
      <span class="flex gap-0.5">
        <span v-for="l in HEAT_LEVELS" :key="l.min" class="h-3 w-5 rounded-[3px]" :class="l.class" :title="`可用率 ${l.label}`" />
      </span>
      好
    </span>
    <span class="flex items-center gap-1.5">
      <span class="h-3 w-5 rounded-[3px]" :class="HEAT_EMPTY_CLASS" />
      无请求
    </span>
  </div>
</template>

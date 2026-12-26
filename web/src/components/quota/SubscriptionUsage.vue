<script setup lang="ts">
import type { QuotaOverflow, RuleUsage } from '@/lib/types'
import { computed } from 'vue'
import { ChevronDown } from '@lucide/vue'
import { useCurrency } from '@/composables/useCurrency'
import { percentText } from '@/lib/limits'
import { modelsSummary } from '@/lib/quota'
import { forecastRow, forecastSummary } from '@/lib/quotaForecast'
import QuotaBar from './QuotaBar.vue'
import RuleUsageItem from './RuleUsageItem.vue'

const props = withDefaults(defineProps<{
  rules: RuleUsage[]
  now?: number
  overflow?: QuotaOverflow | null
}>(), { now: undefined, overflow: null })
const { money } = useCurrency()
const items = computed(() => props.rules.map(rule => ({
  rule,
  row: forecastRow(rule, props.now ?? Date.now(), money),
})))
const rows = computed(() => items.value.flatMap(item => item.row ? [item.row] : []))
const headline = computed(() => forecastSummary(rows.value, items.value.length))
const hasClock = computed(() => rows.value.some(row => !row.flow))
const hasEstimate = computed(() => rows.value.some(row => row.projected > 0))
const percentTextExact = (ratio: number) => `${Math.min(1, Math.max(0, ratio)) * 100}%`
</script>

<template>
  <div v-if="!rows.length" class="grid gap-x-8 gap-y-5" :class="rules.length > 1 ? '@md:grid-cols-2' : ''">
    <RuleUsageItem v-for="r in rules" :key="r.id" :rule="r" :now="now" :overflow="overflow" />
  </div>
  <div v-else class="@container min-w-0 text-sm">
    <div v-if="headline" class="space-y-1 border-b pb-3" role="status">
      <p class="font-medium" :class="headline.warn ? 'text-amber-700 dark:text-amber-400' : ''">
        {{ headline.text }}
      </p>
      <p v-if="headline.detail" class="text-muted-foreground text-xs">
        {{ headline.detail }}
      </p>
    </div>
    <div class="divide-y">
      <div v-for="{ row, rule } in items" :key="rule.id" class="py-4">
        <div v-if="row" class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 tabular-nums @lg:grid-cols-[8.25rem_minmax(0,1fr)_10.5rem] @lg:gap-x-5">
          <p class="font-medium break-words">
            {{ row.name }}<span v-if="row.flow" class="text-muted-foreground text-xs"> · 可用</span>
          </p>
          <div class="relative col-span-full row-start-2 my-1 @lg:col-span-1 @lg:col-start-2 @lg:row-start-1">
            <QuotaBar :ratio="row.used" :label="row.name + (row.flow ? '可用' : '已用')" />
            <span
              v-if="row.projected"
              aria-hidden="true"
              class="bg-action/25 absolute inset-y-0 rounded-r-full"
              :style="{ left: percentTextExact(row.used), width: percentTextExact(row.projected) }"
            />
            <span
              v-if="row.elapsed !== null"
              aria-hidden="true"
              class="bg-foreground ring-card absolute -inset-y-1 w-0.5 -translate-x-1/2 rounded-full ring-1"
              :style="{ left: percentTextExact(row.elapsed) }"
            />
          </div>
          <p class="col-start-2 row-start-1 text-right font-semibold @lg:col-start-3">
            {{ percentText(row.used) }}
          </p>
          <p class="text-muted-foreground text-xs">
            {{ row.deadline }}
          </p>
          <p class="text-muted-foreground text-right text-xs [overflow-wrap:anywhere] @lg:text-left">
            剩 {{ row.available }}
          </p>
          <p class="col-span-full text-xs font-medium @lg:col-span-1 @lg:text-right" :class="row.hit || row.tight ? 'text-amber-700 dark:text-amber-400' : ''">
            {{ row.result }}
          </p>
          <p class="text-muted-foreground col-span-full flex flex-wrap gap-x-3 gap-y-1 text-xs">
            <span v-if="row.remainingTokens" class="text-action font-medium">{{ row.remainingTokens }}</span>
            <span v-if="row.elapsed !== null">时间已过 {{ percentText(row.elapsed) }}</span>
            <span v-if="row.rate">{{ row.rate }}</span>
            <span v-if="row.recovery">{{ row.recovery }}</span>
          </p>
        </div>
        <RuleUsageItem v-else :rule="rule" :now="now" :overflow="overflow" />
      </div>
    </div>
    <div class="text-muted-foreground flex flex-wrap items-baseline justify-between gap-x-3 gap-y-2 border-t pt-3 text-xs">
      <div v-if="hasClock" class="flex flex-wrap items-center gap-x-4 gap-y-1">
        <span class="inline-flex items-center gap-1.5"><i class="bg-action h-1.5 w-3 rounded-full" />已用额度</span>
        <span v-if="hasEstimate" class="inline-flex items-center gap-1.5"><i class="bg-action/35 h-1.5 w-3 rounded-full" />预计再用</span>
        <span class="inline-flex items-center gap-1.5"><i class="bg-foreground h-3 w-0.5" />当前时间</span>
      </div>
      <details class="group/pace min-w-0 open:w-full">
        <summary class="hover:text-foreground flex w-fit cursor-pointer list-none items-center gap-1">
          估算依据
          <ChevronDown class="size-3.5 group-open/pace:rotate-180" aria-hidden="true" />
        </summary>
        <div class="mt-2 space-y-1.5 leading-relaxed">
          <p>根据本订阅的结算记录和当前模型倍率估算。短窗口参考近一小时和本轮用量，长窗口参考最近 7 天内的活跃时段。模型、请求长度或缓存命中变化都会影响结果。</p>
          <p v-if="rows.some(r => r.remainingTokens)">
            剩余 Token 按近 7 天这份套餐的实际输入、输出与缓存用量折算。各窗口单独估算，不包含未来恢复的额度。
          </p>
          <p v-for="row in rows" :key="row.rule.id">
            <span class="text-foreground">{{ row.name }}</span>
            <span v-if="row.budget"> · {{ row.budget }}</span>
            <span v-if="row.rule.models.length"> · 适用 {{ modelsSummary(row.rule.models, 3) }}</span>
            <span v-for="(weight, model) in row.rule.modelWeights" :key="model"> · {{ model }} ×{{ weight }}</span>
          </p>
        </div>
      </details>
    </div>
  </div>
</template>

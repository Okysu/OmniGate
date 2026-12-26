<script setup lang="ts">
import type { PlanFit } from '@/lib/purchaseInsights'
import { ChevronDown } from '@lucide/vue'
import { formatQuotaNumber } from '@/lib/quota'

defineProps<{ fit: PlanFit }>()
const dayLabels = ['无适用请求', '全天够用', '额度不足']
</script>

<template>
  <div class="min-w-0 space-y-2 border-t pt-3 text-xs tabular-nums">
    <div class="flex flex-wrap items-baseline justify-between gap-1">
      <span class="text-muted-foreground">近 {{ fit.replay.days.length }} 天 · 适用模型</span>
      <span class="font-medium">可覆盖 {{ fit.covered }} / {{ fit.active }} 个活跃日</span>
    </div>
    <div class="flex gap-0.5" aria-hidden="true">
      <i
        v-for="(value, i) in fit.replay.days" :key="i" class="h-3 min-w-0 flex-1 rounded-xs"
        :class="value === 1 ? 'bg-blue-500' : value === 2 ? 'bg-amber-500' : 'bg-foreground/15'"
        :title="`第 ${i + 1} 天 · ${dayLabels[value]}`"
      />
    </div>
    <p v-if="fit.short" class="text-amber-700 dark:text-amber-400">
      {{ fit.short }} 天额度不足<span v-if="fit.bottleneck">，主要受「{{ fit.bottleneck }}」限制</span>
    </p>
    <p v-if="fit.unmatched" class="text-muted-foreground">
      同组另有 {{ fit.unmatched.toLocaleString() }} 次请求不在本档模型范围内
    </p>
    <details v-if="fit.estimates.length" class="group">
      <summary class="hover:text-foreground flex cursor-pointer list-none items-start justify-between gap-1">
        <span class="flex flex-col gap-1">
          <span v-for="e in fit.estimates" :key="e.id" class="leading-relaxed">
            {{ e.title }}约可用 <strong class="font-semibold text-blue-700 dark:text-blue-300">{{ e.tokens }}</strong> Token
          </span>
        </span>
        <ChevronDown class="text-muted-foreground mt-0.5 size-3.5 shrink-0 group-open:rotate-180" aria-hidden="true" />
        <span class="sr-only">查看 Token 估算依据</span>
      </summary>
      <div class="bg-muted/60 text-muted-foreground mt-2 space-y-1 rounded-md p-3 leading-relaxed">
        <p>近 7 天 · {{ fit.replay.recent.requests.toLocaleString() }} 次适用文本请求</p>
        <p>输入 {{ formatQuotaNumber(fit.replay.recent.input) }} · 输出 {{ formatQuotaNumber(fit.replay.recent.output) }} · 缓存命中 {{ fit.hitRate }}</p>
        <p>按近 7 天的使用习惯折算，已考虑缓存读写和模型倍率。<span v-if="fit.estimates.length > 1">各窗口额度不可相加。</span></p>
      </div>
    </details>
  </div>
</template>

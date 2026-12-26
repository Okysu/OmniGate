<script setup lang="ts">
import type { PurchaseCard } from '@/lib/purchase'
import type { PlanFit } from '@/lib/purchaseInsights'
import { computed, ref } from 'vue'
import { ArrowDown, ChartNoAxesColumn, ChevronDown } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { compareGroup } from '@/lib/purchaseInsights'

const props = defineProps<{
  groups: { key: string, label: string, cards: PurchaseCard[] }[]
  fits: Map<string, PlanFit>
  owned: Set<string>
}>()
const { money } = useCurrency()
const selected = ref<string>()
const results = computed(() => props.groups.flatMap((g) => {
  const result = compareGroup(g.cards, props.fits, props.owned)
  return result ? [{ key: g.key, label: g.label, ...result }] : []
}).sort((a, b) => b.requests - a.requests))
const active = computed(() => results.value.find(r => r.key === selected.value) ?? results.value[0])

function showOffer(id: string) {
  const card = document.getElementById('offer-' + id)
  card?.focus({ preventScroll: true })
  card?.scrollIntoView({ block: 'center' })
}
</script>

<template>
  <section v-if="fits.size" class="bg-card ring-foreground/10 space-y-3 rounded-xl p-5 ring-1" aria-label="按你的用量选套餐">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="flex items-center gap-2 text-sm font-medium">
        <ChartNoAxesColumn class="size-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
        按你的用量选套餐
        <span v-if="active && results.length === 1" class="text-muted-foreground text-xs">{{ active.label }}</span>
      </h2>
      <div v-if="results.length > 1" class="flex max-w-full flex-wrap gap-1" role="group" aria-label="比较套餐分组">
        <Button
          v-for="item in results" :key="item.key" size="sm" :variant="active?.key === item.key ? 'secondary' : 'ghost'"
          :aria-pressed="active?.key === item.key" class="max-w-full" @click="selected = item.key"
        >
          <span class="truncate">{{ item.label }}</span>
        </Button>
      </div>
    </div>
    <div v-if="active" class="flex flex-wrap items-center justify-between gap-3" aria-live="polite">
      <div v-if="active.choice" class="min-w-0 space-y-1">
        <p class="text-base font-semibold break-words">
          {{ active.choice.current ? `你现在的 ${active.choice.plan.name} 就够用` : `推荐 ${active.choice.plan.name}` }}
        </p>
        <p class="text-muted-foreground text-sm leading-relaxed">
          近 30 天，本组 {{ active.requests.toLocaleString() }} 次请求分布在 {{ active.choice.fit.active }} 个活跃日，单份可全部覆盖。
          {{ active.choice.current ? '按这个节奏，暂时不用升级。' : '满足用量的月套餐中，这档整期价格最低。' }}
        </p>
      </div>
      <div v-else-if="active.wallet" class="space-y-1">
        <p class="text-base font-semibold">
          {{ active.reason }}
        </p>
        <p class="text-muted-foreground text-sm">
          近 30 天本组按量实扣 {{ money(active.wallet.spent) }}，可完整覆盖的月套餐最低 {{ money(active.wallet.price) }}。
        </p>
      </div>
      <p v-else class="text-sm">
        {{ active.reason }}
      </p>
      <Button v-if="active.choice" size="sm" variant="outline" @click="showOffer(active.choice.plan.id)">
        查看该档 <ArrowDown aria-hidden="true" />
      </Button>
    </div>
    <div class="flex flex-wrap items-start justify-between gap-2 border-t pt-3 text-xs">
      <div class="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1">
        <span class="inline-flex items-center gap-1.5"><i class="size-2 rounded-sm bg-blue-500" />全天够用</span>
        <span class="inline-flex items-center gap-1.5"><i class="size-2 rounded-sm bg-amber-500" />额度不足</span>
        <span class="inline-flex items-center gap-1.5"><i class="bg-foreground/15 size-2 rounded-sm" />无适用请求</span>
      </div>
      <details class="group open:w-full">
        <summary class="text-muted-foreground hover:text-foreground flex w-fit cursor-pointer list-none items-center gap-1">
          怎么估算的 <ChevronDown class="size-3.5 group-open:rotate-180" aria-hidden="true" />
        </summary>
        <div class="text-muted-foreground mt-2 max-w-prose space-y-1 leading-relaxed">
          <p>按近 30 天保留的成功计费记录，逐次套用当前价格和各档额度规则。每格代表 24 小时，最右为最近一天。有效期不足 30 天的套餐只看对应时长。</p>
          <p>假设单独开通一份，不叠加现有订阅、钱包或重置卡。只要有一笔适用请求无法完整覆盖，当天就记为额度不足。续费不会提前刷新额度。</p>
          <p>推荐只比较同组 30 天的非叠加月套餐，优先保留够用的现有档位。比较整期价格，不抵扣升级差价。加油包单独估算。</p>
          <p>Token 估算采用近 7 天适用请求的输入、输出和缓存比例。不同窗口同时生效，额度不可相加。实际可用量随模型和请求内容变化。</p>
        </div>
      </details>
    </div>
  </section>
</template>

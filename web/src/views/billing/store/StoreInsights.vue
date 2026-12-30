<script setup lang="ts">
import Disclosure from '@/components/Disclosure.vue'
import type { PurchaseCard } from '@/lib/purchase'
import type { PlanFit } from '@/lib/purchaseInsights'
import { computed, ref } from 'vue'
import { ArrowDown } from '@lucide/vue'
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
  <section v-if="active" class="bg-muted/60 space-y-3 rounded-xl p-5" aria-label="按你的用量选套餐">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="flex items-center gap-2 text-sm font-medium">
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
    <div class="flex flex-wrap items-center justify-between gap-3" aria-live="polite">
      <div v-if="active.choice" class="min-w-0 space-y-1">
        <p class="text-base font-semibold break-words">
          {{ active.choice.current ? `你现在的 ${active.choice.plan.name} 就够用` : `推荐 ${active.choice.plan.name}` }}
        </p>
        <p class="text-muted-foreground text-sm leading-relaxed">
          {{ active.choice.current ? '近 30 天的用量它都能覆盖，不用升级。' : '能覆盖你近 30 天用量的月套餐里，它最便宜。' }}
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
    <div class="text-xs">
      <Disclosure title="怎么算的">
        <div class="text-muted-foreground max-w-prose space-y-1 leading-relaxed">
          <p>把近 30 天成功计费的请求逐次套进各档额度，只推荐每天都够用的 30 天套餐，再选整期价格最低的一档。</p>
          <p>假设只开通这一份，不算现有订阅、余额和重置卡，也不抵扣升级差价。</p>
        </div>
      </Disclosure>
    </div>
  </section>
</template>

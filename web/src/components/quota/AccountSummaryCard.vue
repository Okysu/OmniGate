<script setup lang="ts">
import type { NormalizedLimits } from '@/lib/limits'
import type { QuotaOverflow, Subscription, Wallet } from '@/lib/types'
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { useDeadlineClock } from '@/composables/useDeadlineClock'
import { formatDateTime } from '@/lib/format'
import { availableWeeklyFlex, isDepletedPack, weeklyFlexDeadline } from '@/lib/quota'
import RuleUsageItem from './RuleUsageItem.vue'
import WalletPanel from './WalletPanel.vue'

/** Overview: every plan with what is left and when it resets, beside the wallet. */
const props = defineProps<{
  wallet: Wallet | null
  walletError?: string | null
  /** Active subscriptions in the order they are used; null = loading or unavailable. */
  subscriptions: Subscription[] | null
  limits: NormalizedLimits | null
  overflow: QuotaOverflow | null
}>()

const { money } = useCurrency()
const visible = computed(() => props.subscriptions?.filter(s => !isDepletedPack(s)) ?? [])
/** Without a plan the wallet pays; the overflow preference only matters once a plan is used up. */
const emptyNote = computed(() => {
  if (!props.subscriptions?.length)
    return '请求从钱包余额扣费。'
  if (props.overflow === 'block')
    return '套餐额度已用完，套餐内模型的请求会被拒绝，可在「钱包与订阅」中改为从余额扣费。'
  return props.overflow === 'wallet' ? '套餐额度已用完，请求从钱包余额扣费。' : '套餐额度已用完。'
})
const now = useDeadlineClock(() => visible.value.map(s => weeklyFlexDeadline(s.rules[0])))
const details = computed(() => {
  if (props.limits) {
    return [
      { label: '今日消费', value: money(props.limits.usage.dailySpent) },
      { label: '本月消费', value: money(props.limits.usage.monthlySpent) },
    ]
  }
  return props.wallet ? [{ label: '余额', value: money(props.wallet.balance) }, { label: '预留', value: money(props.wallet.reserved) }] : []
})
</script>

<template>
  <section class="bg-card text-card-foreground grid overflow-hidden rounded-xl border lg:grid-cols-[minmax(0,1fr)_18rem]" aria-label="套餐额度与余额">
    <div class="min-w-0 divide-y">
      <template v-if="visible.length">
        <article v-for="s in visible" :key="s.id" class="@container space-y-4 p-5 sm:px-6" :aria-label="`订阅：${s.plan.name}`">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            <h2 class="min-w-0 truncate font-semibold">
              {{ s.plan.name }}
            </h2>
            <span class="text-muted-foreground text-sm tabular-nums" :title="formatDateTime(s.endsAt)">{{ formatDateTime(s.endsAt).slice(0, 10) }} 到期</span>
          </div>
          <div class="grid gap-x-8 gap-y-5" :class="s.rules.length > 1 ? '@md:grid-cols-2' : ''">
            <RuleUsageItem v-for="r in s.rules" :key="r.id" :rule="r" :now="now" />
          </div>
          <Button v-if="availableWeeklyFlex(s.rules[0], now)" variant="link" class="h-auto justify-start p-0 text-left whitespace-normal" as-child>
            <RouterLink to="/console/billing">
              可开启弹性周额度，最多提前使用 {{ money(availableWeeklyFlex(s.rules[0], now)!.cap) }}
            </RouterLink>
          </Button>
        </article>
      </template>
      <div v-else-if="subscriptions" class="flex h-full flex-wrap items-center justify-between gap-3 p-5 sm:px-6">
        <div class="space-y-1">
          <h2 class="font-semibold">
            没有可用的套餐
          </h2>
          <p class="text-muted-foreground text-sm">
            {{ emptyNote }}
          </p>
        </div>
        <Button size="sm" as-child>
          <RouterLink to="/console/store">
            购买套餐
          </RouterLink>
        </Button>
      </div>
      <p v-else class="text-muted-foreground p-5 text-sm sm:px-6">
        套餐额度可在「钱包与订阅」中查看。
      </p>
    </div>
    <WalletPanel class="border-t lg:border-t-0 lg:border-l" :wallet="wallet" :error="walletError" :details="details">
      <Button variant="outline" size="sm" as-child>
        <RouterLink to="/console/billing">
          充值与明细
        </RouterLink>
      </Button>
    </WalletPanel>
  </section>
</template>

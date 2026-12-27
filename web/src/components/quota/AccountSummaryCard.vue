<script setup lang="ts">
import type { NormalizedLimits } from '@/lib/limits'
import type { QuotaOverflow, Subscription, Wallet } from '@/lib/types'
import { computed } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { useDeadlineClock } from '@/composables/useDeadlineClock'
import { formatDateTime } from '@/lib/format'
import { availableWeeklyFlex, isDepletedPack, QUOTA_OVERFLOW_BADGE, weeklyFlexDeadline } from '@/lib/quota'
import SubscriptionUsage from './SubscriptionUsage.vue'
import WalletPanel from './WalletPanel.vue'

/** Overview: wallet balance beside the quota windows of the plan used first. */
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
const current = computed(() => visible.value[0])
const now = useDeadlineClock(() => [weeklyFlexDeadline(current.value?.rules[0])])
const offer = computed(() => availableWeeklyFlex(current.value?.rules[0], now.value))
const others = computed(() => visible.value.length - 1)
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
  <section class="bg-card text-card-foreground grid overflow-hidden rounded-xl border lg:grid-cols-[minmax(16rem,4fr)_11fr]" aria-label="账户余额与套餐额度">
    <WalletPanel :wallet="wallet" :error="walletError" :details="details" />
    <div class="@container flex min-w-0 flex-col justify-center gap-4 p-5 sm:p-6">
      <template v-if="current">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <h2 class="truncate font-semibold">
              {{ current.plan.name }}
            </h2>
            <Badge v-if="overflow" class="bg-action/10 text-action border-transparent font-normal">
              {{ QUOTA_OVERFLOW_BADGE[overflow] }}
            </Badge>
            <RouterLink v-if="others > 0" to="/console/billing" class="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline">
              另有 {{ others }} 个订阅
            </RouterLink>
          </div>
          <span class="text-muted-foreground text-sm tabular-nums" :title="formatDateTime(current.endsAt)">{{ formatDateTime(current.endsAt).slice(0, 10) }} 到期</span>
        </div>
        <SubscriptionUsage :rules="current.rules" :now="now" :overflow="overflow" />
        <Button v-if="offer" variant="link" class="h-auto justify-start p-0 text-left whitespace-normal" as-child>
          <RouterLink to="/console/billing">
            本周已用完，可提前使用下周 {{ money(offer.cap) }} 额度 →
          </RouterLink>
        </Button>
      </template>
      <div v-else-if="subscriptions" class="flex flex-wrap items-center justify-between gap-3">
        <div class="space-y-1">
          <h2 class="font-semibold">
            暂无可用套餐
          </h2>
          <p class="text-muted-foreground text-sm">
            {{ overflow === 'wallet' ? '请求按钱包余额计费。' : '可前往「钱包与订阅」查看套餐和计费设置。' }}
          </p>
        </div>
        <Button variant="outline" size="sm" as-child>
          <RouterLink to="/console/store">
            购买套餐
          </RouterLink>
        </Button>
      </div>
      <p v-else class="text-muted-foreground text-sm">
        套餐额度可在「钱包与订阅」中查看。
      </p>
    </div>
  </section>
</template>

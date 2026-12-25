<script setup lang="ts">
import type { QuotaOverflow, Subscription } from '@/lib/types'
import { computed } from 'vue'
import { ArrowUpRight } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { formatDateTime } from '@/lib/format'
import { formatRemaining, isDepletedPack, modelsSummary, QUOTA_OVERFLOW_BADGE, SUBSCRIPTION_SOURCE_LABELS } from '@/lib/quota'
import RuleUsageItem from './RuleUsageItem.vue'
import SubscriptionStatusBadge from './SubscriptionStatusBadge.vue'

const props = defineProps<{
  subscription: Subscription
  now?: number
  /** The owner's 「套餐额度用完后」 preference; omitted when unknown (e.g. still loading). */
  overflow?: QuotaOverflow | null
  /** Owner's own billing page: link an active subscription to 购买套餐 (renew / upgrade). Never in admin views. */
  storeLink?: boolean
}>()

const live = computed(() => props.subscription.status === 'active')
const depleted = computed(() => live.value && isDepletedPack(props.subscription))
const exceeded = computed(() => live.value && props.subscription.rules.some(r => r.exceeded))
</script>

<template>
  <article
    class="bg-card text-card-foreground @container flex min-w-0 flex-col gap-5 rounded-xl border p-5 sm:p-6"
    :class="exceeded && !depleted ? 'border-destructive/40' : ''"
    :aria-label="`订阅：${subscription.plan.name}`"
  >
    <header class="flex flex-wrap items-start justify-between gap-2">
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <h3 class="truncate font-semibold">
          {{ subscription.plan.name }}
        </h3>
        <Badge v-if="live && !depleted && overflow" class="bg-action/10 text-action border-transparent font-normal" data-testid="overflow-note">
          {{ QUOTA_OVERFLOW_BADGE[overflow] }}
        </Badge>
        <Badge v-if="depleted" variant="secondary">
          已用完
        </Badge>
        <Badge v-else-if="exceeded" variant="destructive">
          已达上限
        </Badge>
        <SubscriptionStatusBadge v-if="!live" :status="subscription.status" />
      </div>
      <p class="text-muted-foreground text-sm tabular-nums" :title="`${formatDateTime(subscription.startsAt)} 至 ${formatDateTime(subscription.endsAt)}`">
        {{ formatDateTime(subscription.endsAt).slice(0, 10) }} 到期<template v-if="live">
          · {{ formatRemaining(subscription.endsAt, now) }}
        </template>
      </p>
    </header>
    <div class="grid gap-x-8 gap-y-5" :class="subscription.rules.length > 1 ? '@md:grid-cols-2' : ''">
      <RuleUsageItem v-for="r in subscription.rules" :key="r.id" :rule="r" :now="now" :live="live && !depleted" :overflow="overflow" />
    </div>
    <footer class="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 border-t pt-3 text-xs">
      <span>适用模型：{{ modelsSummary(subscription.models, 3) }}</span>
      <span>来源：{{ subscription.benefitGroupId ? '用户组福利' : SUBSCRIPTION_SOURCE_LABELS[subscription.source] ?? subscription.source }}</span>
      <RouterLink
        v-if="live && storeLink"
        to="/console/store"
        class="text-primary ml-auto inline-flex items-center gap-0.5 font-medium underline-offset-4 hover:underline"
        data-testid="subscription-store-link"
      >
        续费 / 升级
        <ArrowUpRight class="size-3.5" aria-hidden="true" />
      </RouterLink>
    </footer>
  </article>
</template>

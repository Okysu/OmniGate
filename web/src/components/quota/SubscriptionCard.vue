<script setup lang="ts">
import type { QuotaOverflow, Subscription } from '@/lib/types'
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { billingApi } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'
import { ArrowUpRight } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { formatDateTime } from '@/lib/format'
import { blockingRule, exceededNote, formatUntil, isDepletedPack, modelsSummary, resetInfo, ruleTitle, SUBSCRIPTION_SOURCE_LABELS } from '@/lib/quota'
import RuleUsageItem from './RuleUsageItem.vue'
import WeeklyFlexNotice from './WeeklyFlexNotice.vue'
import SubscriptionStatusBadge from './SubscriptionStatusBadge.vue'

const props = defineProps<{
  subscription: Subscription
  now?: number
  /** The owner's 「套餐额度用完后」 preference; omitted when unknown (e.g. still loading). */
  overflow?: QuotaOverflow | null
  /** Owner's own billing page: link an active subscription to 购买套餐 (renew / upgrade). Never in admin views. */
  storeLink?: boolean
}>()

const emit = defineEmits<{ finished: [], quotaChanged: [] }>()
const router = useRouter()
const { money } = useCurrency()
const confirming = ref(false)
const finishing = ref(false)
async function finish() {
  if (finishing.value || !props.subscription.canFinishDepleted) return
  finishing.value = true
  const { id, plan } = props.subscription
  try {
    await billingApi.finishDepleted(id)
    confirming.value = false
    emit('finished')
    toast.success('订阅已结束，购买记录已保留')
    if (router.currentRoute.value.path === '/console/billing')
      void router.push({ path: '/console/store', query: { plan: plan.id } })
  }
  catch (err) {
    toast.error(errorMessage(err))
  }
  finally { finishing.value = false }
}
const live = computed(() => props.subscription.status === 'active')
const depleted = computed(() => live.value && isDepletedPack(props.subscription))
/** The used-up quota that keeps the whole plan from serving requests. */
const blocked = computed(() => {
  const rule = live.value ? blockingRule(props.subscription) : null
  if (!rule)
    return null
  const reset = resetInfo(rule, props.now ?? Date.now(), money)
  return { title: ruleTitle(rule), text: reset.hint ? `${reset.text}（${reset.hint}）` : reset.text }
})
/** Used-up quotas that only cover some models: the rest of the plan still works. */
const partial = computed(() => (live.value && !blocked.value && !depleted.value ? props.subscription.rules.filter(r => r.exceeded && r.models.length) : []))
</script>

<template>
  <article
    class="bg-card text-card-foreground @container flex min-w-0 flex-col gap-5 rounded-xl border p-5 sm:p-6"
    :aria-label="`订阅：${subscription.plan.name}`"
  >
    <header class="flex flex-wrap items-start justify-between gap-2">
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <h3 class="truncate font-semibold">
          {{ subscription.plan.name }}
        </h3>
        <Badge v-if="blocked || depleted" variant="destructive">
          已用完
        </Badge>
        <SubscriptionStatusBadge v-if="!live" :status="subscription.status" />
      </div>
      <p class="text-muted-foreground text-sm tabular-nums" :title="`${formatDateTime(subscription.startsAt)} 至 ${formatDateTime(subscription.endsAt)}`">
        {{ formatDateTime(subscription.endsAt).slice(0, 10) }} 到期<template v-if="live">
          （{{ formatUntil(subscription.endsAt, now) }}）
        </template>
      </p>
    </header>
    <p v-if="blocked && !depleted" class="bg-destructive/8 rounded-lg px-3 py-2 text-sm" role="status" data-testid="overflow-note">
      「{{ blocked.title }}」已用完，{{ blocked.text }}。{{ exceededNote(overflow) }}
    </p>
    <p v-for="r in partial" :key="r.id" class="bg-destructive/8 rounded-lg px-3 py-2 text-sm" role="status">
      「{{ ruleTitle(r) }}」已用完，仅影响 {{ modelsSummary(r.models, 3) }}。{{ exceededNote(overflow) }}
    </p>
    <div class="grid gap-x-8 gap-y-5" :class="subscription.rules.length > 1 ? '@md:grid-cols-2' : ''">
      <RuleUsageItem v-for="r in subscription.rules" :key="r.id" :rule="r" :now="now" :live="live" />
    </div>
    <WeeklyFlexNotice
      v-if="live && storeLink && subscription.rules[0]?.weeklyFlex"
      :subscription="subscription" :now="now" @refresh="emit('quotaChanged')"
    />
    <footer class="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 border-t pt-3 text-xs">
      <span>适用模型：{{ modelsSummary(subscription.models, 3) }}</span>
      <span>来源：{{ subscription.benefitGroupId ? '用户组福利' : SUBSCRIPTION_SOURCE_LABELS[subscription.source] ?? subscription.source }}</span>
      <Button v-if="live && storeLink && subscription.canFinishDepleted" class="ml-auto" size="sm" variant="outline" @click="confirming = true">
        结束已用完的订阅
      </Button>
      <RouterLink
        v-else-if="live && storeLink"
        to="/console/store"
        class="text-primary ml-auto inline-flex items-center gap-0.5 font-medium underline-offset-4 hover:underline"
        data-testid="subscription-store-link"
      >
        续费 / 升级
        <ArrowUpRight class="size-3.5" aria-hidden="true" />
      </RouterLink>
    </footer>
    <ConfirmDialog v-if="storeLink" v-model:open="confirming" :title="'结束「' + subscription.plan.name + '」？'" description="当前已无可用额度，到期前也不会恢复。结束后无法恢复，不退款，历史记录保留。下一次购买将按新购办理，价格和库存以商店为准。" confirm-text="确认结束并前往商店" destructive :loading="finishing" @confirm="finish" />
  </article>
</template>

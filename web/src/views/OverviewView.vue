<script setup lang="ts">
import type { NormalizedLimits } from '@/lib/limits'
import type { QuotaOverflow, StatsSummary, Wallet as WalletInfo } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { ArrowRight, KeyRound } from '@lucide/vue'
import WorkspacePanel from '@/components/WorkspacePanel.vue'
import PageHeader from '@/components/PageHeader.vue'
import AccountSummaryCard from '@/components/quota/AccountSummaryCard.vue'
import AlertsSummaryCard from '@/components/notifications/AlertsSummaryCard.vue'
import StatStrip from '@/components/StatStrip.vue'
import StatTile from '@/components/StatTile.vue'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { useMySubscriptions } from '@/composables/useMySubscriptions'
import { errorMessage } from '@/lib/api'
import { billingApi, logsApi } from '@/lib/endpoints'
import { formatCompact, formatMs, formatNumber, formatPercent } from '@/lib/format'
import { normalizeBillingLimits } from '@/lib/limits'
import { isQuotaOverflow } from '@/lib/quota'
import { presetRange } from '@/lib/timeRange'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const { money } = useCurrency()

const canStats = computed(() => auth.can('stats.own'))
const canBilling = computed(() => auth.can('billing.own'))

const stats = ref<StatsSummary | null>(null)
const statsError = ref<string | null>(null)
const statsLoading = ref(false)
const wallet = ref<WalletInfo | null>(null)
const walletError = ref<string | null>(null)

async function loadStats() {
  statsLoading.value = true
  statsError.value = null
  try {
    stats.value = await logsApi.summary(presetRange('24h'))
  }
  catch (err) {
    statsError.value = errorMessage(err)
  }
  finally {
    statsLoading.value = false
  }
}

async function loadWallet() {
  walletError.value = null
  try {
    wallet.value = await billingApi.wallet()
  }
  catch (err) {
    walletError.value = errorMessage(err)
  }
}

const { subscriptions } = useMySubscriptions(() => canBilling.value)
const limits = ref<NormalizedLimits | null>(null)
const overflow = ref<QuotaOverflow | null>(null)
// Optional parts of the account card; the billing page shows their errors.
async function loadPlanUsage() {
  await Promise.allSettled([
    billingApi.limits().then((r) => { limits.value = normalizeBillingLimits(r) }),
    billingApi.preferences().then((r) => { overflow.value = isQuotaOverflow(r.quotaOverflow) ? r.quotaOverflow : null }),
  ])
}
const activeSubs = computed(() => subscriptions.value?.filter(s => s.status === 'active') ?? null)

onMounted(() => {
  if (canStats.value)
    void loadStats()
  if (canBilling.value) {
    void loadWallet()
    void loadPlanUsage()
  }
})

const totals = computed(() => stats.value?.totals ?? null)

const greeting = computed(() => {
  const h = new Date().getHours()
  if (h < 6)
    return '夜深了'
  if (h < 12)
    return '早上好'
  if (h < 18)
    return '下午好'
  return '晚上好'
})
</script>

<template>
  <div class="space-y-8">
    <PageHeader :title="`${greeting}，${auth.user?.displayName ?? ''}`">
      <template v-if="auth.can('keys.own')" #actions>
        <Button variant="outline" size="sm" as-child>
          <RouterLink to="/console/plaza">
            查看可用模型
          </RouterLink>
        </Button>
        <Button size="sm" as-child>
          <RouterLink to="/console/keys">
            <KeyRound />
            管理 API Key
          </RouterLink>
        </Button>
      </template>
    </PageHeader>

    <WorkspacePanel />

    <AccountSummaryCard v-if="canBilling" :wallet="wallet" :wallet-error="walletError" :subscriptions="activeSubs" :limits="limits" :overflow="overflow" />

    <section v-if="canStats" class="space-y-3">
      <div class="flex items-center justify-between gap-2">
        <h2 class="text-base font-semibold">
          近 24 小时{{ auth.can('stats.all') ? ' · 全部用户' : '' }}
        </h2>
        <Button variant="ghost" size="sm" as-child>
          <RouterLink to="/console/stats?range=24h">
            查看统计
            <ArrowRight />
          </RouterLink>
        </Button>
      </div>
      <p v-if="statsError" class="text-destructive text-sm">
        无法加载统计：{{ statsError }}
        <Button variant="link" size="sm" class="h-auto p-0" @click="loadStats">
          重试
        </Button>
      </p>
      <StatStrip v-else columns="grid-cols-2 lg:grid-cols-4">
        <StatTile label="请求数" :value="formatNumber(totals?.requests)" :hint="totals ? `4xx 拒绝 ${formatNumber(totals.rejected ?? 0)} · 5xx 失败 ${formatNumber(totals.errors)}` : undefined" :loading="statsLoading && !totals" />
        <StatTile label="服务失败率" hint="只算 5xx" :value="totals && totals.requests > 0 ? formatPercent(totals.errors / totals.requests) : '—'" :loading="statsLoading && !totals" />
        <StatTile label="P95 延迟" :value="formatMs(totals?.latencyP95Ms)" hint="95% 的请求快于此" :loading="statsLoading && !totals" />
        <StatTile
          label="Tokens 入 / 出"
          :value="totals ? `${formatCompact(totals.inputTokens)} / ${formatCompact(totals.outputTokens)}` : '—'"
          :hint="totals ? `费用 ${money(totals.charge)}` : undefined"
          :loading="statsLoading && !totals"
        />
      </StatStrip>
    </section>

    <!-- Hidden for users who manage no channels. -->
    <AlertsSummaryCard :expect-channels="auth.can('channels.manage')" />
  </div>
</template>

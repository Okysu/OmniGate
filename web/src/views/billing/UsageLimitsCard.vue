<script setup lang="ts">
import type { NormalizedLimits } from '@/lib/limits'
import { computed, onMounted, ref } from 'vue'
import { RefreshCw } from '@lucide/vue'
import ErrorState from '@/components/ErrorState.vue'
import QuotaMeter from '@/components/quota/QuotaMeter.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useCurrency } from '@/composables/useCurrency'
import { isApiError } from '@/lib/api'
import { billingApi } from '@/lib/endpoints'
import { formatNumber } from '@/lib/format'
import { isNonUnitMultiplier, multiplierLabel, MULTIPLIER_TONE_CLASSES, multiplierTone } from '@/lib/groups'
import { amountLeft, normalizeBillingLimits, spendLimitText } from '@/lib/limits'
import type { ResetInfo } from '@/lib/quota'
import { resetAt } from '@/lib/quota'

/** "用量限额" of 钱包与订阅 (phase8 §2.3 `GET /api/billing/limits`); hidden on older backends. */
const { money } = useCurrency()

const data = ref<NormalizedLimits | null>(null)
const loading = ref(false)
const error = ref<unknown>(null)
/** The backend does not have the endpoint (404 / 501): hide the card. */
const unsupported = ref(false)

async function load() {
  loading.value = true
  error.value = null
  try {
    data.value = normalizeBillingLimits(await billingApi.limits())
  }
  catch (err) {
    if (isApiError(err) && (err.status === 404 || err.status === 501))
      unsupported.value = true
    else
      error.value = err
  }
  finally {
    loading.value = false
  }
}
onMounted(load)
defineExpose({ load })

/** With a limit: what is left of it. Without one: only what was used. */
interface Row {
  key: string
  label: string
  used: string
  limit: { left: string, total: string, ratio: number } | null
  reset: ResetInfo
}

const rows = computed<Row[]>(() => {
  const d = data.value
  if (!d)
    return []
  const l = d.group.limits
  const u = d.usage
  const now = Date.now()
  const day = u.dayResetsAt ? resetAt(u.dayResetsAt, now) : { text: '每天零点重置' }
  const month = u.monthResetsAt ? resetAt(u.monthResetsAt, now) : { text: '每月 1 日零点重置' }
  const spend = (used: string, limit: string | null) => {
    if (limit === null)
      return null
    const left = amountLeft(used, limit)
    return { left: money(left.amount), total: money(limit), ratio: left.ratio }
  }
  const rpdLeft = Math.max(0, (l.rpd ?? 0) - u.rpdUsed)
  return [
    {
      key: 'rpd',
      label: '今日请求',
      used: `${formatNumber(u.rpdUsed)} 次`,
      limit: l.rpd === null ? null : { left: formatNumber(rpdLeft), total: `${formatNumber(l.rpd)} 次`, ratio: l.rpd > 0 ? rpdLeft / l.rpd : 0 },
      reset: day,
    },
    { key: 'daily', label: '今日消费', used: money(u.dailySpent), limit: spend(u.dailySpent, l.dailySpend), reset: day },
    { key: 'monthly', label: '本月消费', used: money(u.monthlySpent), limit: spend(u.monthlySpent, l.monthlySpend), reset: month },
  ]
})
const keyRows = computed(() => (data.value?.keys ?? []).filter(k => k.spendLimit).map((k) => {
  const left = amountLeft(k.spent, k.spendLimit!.amount)
  const reset: ResetInfo | null = k.spendLimit!.window === 'total' ? { text: '不重置，用完为止' } : k.resetsAt ? resetAt(k.resetsAt) : null
  return { id: k.id, name: k.name, left: money(left.amount), ratio: left.ratio, total: spendLimitText(k.spendLimit!, money), reset }
}))
const multiplier = computed(() => data.value?.group.priceMultiplier ?? null)
const description = computed(() => {
  const tz = data.value?.group.timezone
  return `由用户组决定${tz ? `，按 ${tz} 时间计日和月` : ''}。只统计平台渠道的费用，用完后请求返回 429。`
})
</script>

<template>
  <Card v-if="!unsupported" data-testid="usage-limits">
    <CardHeader>
      <div class="flex items-start justify-between gap-2">
        <div class="min-w-0 space-y-1.5">
          <CardTitle class="flex flex-wrap items-center gap-2 text-base">
            账户限额
            <Badge v-if="data?.group.name" variant="secondary" class="font-normal" data-testid="limits-group">
              {{ data.group.name }}
            </Badge>
            <Badge v-if="multiplier && isNonUnitMultiplier(multiplier)" variant="outline" class="font-normal tabular-nums" :class="MULTIPLIER_TONE_CLASSES[multiplierTone(multiplier)]">
              价格 {{ multiplierLabel(multiplier) }}
            </Badge>
          </CardTitle>
          <CardDescription>
            {{ description }}
          </CardDescription>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="刷新用量限额" :disabled="loading" @click="load">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
        </Button>
      </div>
    </CardHeader>
    <CardContent class="space-y-4">
      <ErrorState v-if="error" :error="error" @retry="load" />
      <div v-else-if="!data" class="grid gap-3 md:grid-cols-3">
        <Skeleton v-for="i in 3" :key="i" class="h-20 w-full" />
      </div>
      <template v-else>
        <div class="grid gap-x-8 gap-y-5 md:grid-cols-3">
          <template v-for="r in rows" :key="r.key">
            <QuotaMeter v-if="r.limit" :title="r.label" :remaining="r.limit.ratio" :left="r.limit.left" :total="r.limit.total" :reset="r.reset" :data-testid="`limit-${r.key}`" />
            <div v-else class="space-y-1 text-sm" :data-testid="`limit-${r.key}`">
              <p class="font-medium">
                {{ r.label }}
              </p>
              <p class="text-muted-foreground tabular-nums">
                已用 {{ r.used }} · 不限
              </p>
            </div>
          </template>
        </div>
        <p v-if="data.group.limits.rpm !== null" class="text-muted-foreground text-xs" data-testid="limit-rpm">
          每分钟最多 {{ formatNumber(data.group.limits.rpm) }} 次请求（所有 API Key 合计）。
        </p>

        <div v-if="keyRows.length" class="space-y-4 border-t pt-4">
          <p class="text-sm font-medium">
            API Key 消费上限
          </p>
          <ul class="grid gap-x-8 gap-y-5 md:grid-cols-3" data-testid="limits-keys">
            <li v-for="k in keyRows" :key="k.id" class="min-w-0">
              <QuotaMeter :title="k.name" :remaining="k.ratio" :left="k.left" :total="k.total" :reset="k.reset" />
            </li>
          </ul>
        </div>
      </template>
    </CardContent>
  </Card>
</template>

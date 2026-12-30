<script setup lang="ts">
import type { LedgerEntry, QuotaOverflow, Wallet } from '@/lib/types'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChevronDown, Loader2, Package, ReceiptText, RefreshCw, ShoppingCart } from '@lucide/vue'
import { toast } from 'vue-sonner'
import DataPagination from '@/components/DataPagination.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SubscriptionCard from '@/components/quota/SubscriptionCard.vue'
import WalletPanel from '@/components/quota/WalletPanel.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useCurrency } from '@/composables/useCurrency'
import { useDeadlineClock } from '@/composables/useDeadlineClock'
import { useMySubscriptions } from '@/composables/useMySubscriptions'
import { errorMessage, isApiError } from '@/lib/api'
import { billingApi } from '@/lib/endpoints'
import { formatDateTime } from '@/lib/format'
import { LEDGER_KIND_LABELS, REF_TYPE_LABELS } from '@/lib/labels'
import { amountSign } from '@/lib/money'
import { isAbortError, queryInt } from '@/lib/query'
import ChoiceCards from '@/components/ChoiceCards.vue'
import { isQuotaOverflow, PLAN_ERROR_MESSAGES, QUOTA_OVERFLOW_OPTIONS, QUOTA_OVERFLOW_SHORT, weeklyFlexDeadline } from '@/lib/quota'
import { normalizeRedeemCode, REDEEM_ERROR_MESSAGES } from '@/lib/redeem'
import ResetCardsSection from './reset-cards/ResetCardsSection.vue'
import SubscriptionOrder from './SubscriptionOrder.vue'
import UsageLimitsCard from './UsageLimitsCard.vue'

const PAGE_SIZE = 20

const route = useRoute()
const router = useRouter()
const { money } = useCurrency()

// ---------- wallet ----------
const wallet = ref<Wallet | null>(null)
const walletLoading = ref(false)
const walletError = ref<unknown>(null)
async function loadWallet() {
  walletLoading.value = true
  walletError.value = null
  try {
    wallet.value = await billingApi.wallet()
  }
  catch (err) {
    walletError.value = err
  }
  finally {
    walletLoading.value = false
  }
}
onMounted(loadWallet)

// ---------- ledger ----------
const page = computed(() => queryInt(route.query.page, 1))
const ledger = ref<LedgerEntry[]>([])
const total = ref(0)
const ledgerLoading = ref(false)
const ledgerError = ref<unknown>(null)
let controller: AbortController | null = null
async function loadLedger() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  ledgerLoading.value = true
  ledgerError.value = null
  try {
    const res = await billingApi.ledger({ page: page.value, pageSize: PAGE_SIZE }, ctrl.signal)
    ledger.value = res.items
    total.value = res.total
  }
  catch (err) {
    if (!isAbortError(err))
      ledgerError.value = err
  }
  finally {
    if (controller === ctrl)
      ledgerLoading.value = false
  }
}
watch(page, loadLedger, { immediate: true })
onBeforeUnmount(() => controller?.abort())

// ---------- subscriptions ----------
const { subscriptions, subsLoading, subsError, loadSubscriptions } = useMySubscriptions()
const activeSubs = computed(() => (subscriptions.value ?? []).filter(s => s.status === 'active'))
const now = useDeadlineClock(() => activeSubs.value.map(s => weeklyFlexDeadline(s.rules[0])))
const pastSubs = computed(() => (subscriptions.value ?? []).filter(s => s.status !== 'active'))
const pastOpen = ref(false)

// ---------- quota overflow preference ----------
const overflow = ref<QuotaOverflow | null>(null)
const prefLoading = ref(false)
const prefError = ref<unknown>(null)
const prefSaving = ref(false)
async function loadPreferences() {
  prefLoading.value = true
  prefError.value = null
  try {
    const res = await billingApi.preferences()
    overflow.value = isQuotaOverflow(res.quotaOverflow) ? res.quotaOverflow : 'block'
  }
  catch (err) {
    prefError.value = err
  }
  finally {
    prefLoading.value = false
  }
}
onMounted(loadPreferences)

async function setOverflow(value: QuotaOverflow) {
  if (prefSaving.value || value === overflow.value)
    return
  const previous = overflow.value
  overflow.value = value
  prefSaving.value = true
  try {
    const res = await billingApi.updatePreferences({ quotaOverflow: value })
    overflow.value = res.quotaOverflow
    toast.success('设置已保存', { description: `套餐额度用完后：${QUOTA_OVERFLOW_SHORT[res.quotaOverflow]}` })
  }
  catch (err) {
    overflow.value = previous
    toast.error('保存失败', { description: errorMessage(err) })
  }
  finally {
    prefSaving.value = false
  }
}

const limitsCard = ref<InstanceType<typeof UsageLimitsCard> | null>(null)
const cardsSection = ref<InstanceType<typeof ResetCardsSection> | null>(null)
function refresh() {
  void limitsCard.value?.load()
  void cardsSection.value?.load()
  void loadWallet()
  void loadLedger()
  void loadSubscriptions()
  void loadPreferences()
}

// ---------- redeem ----------
const code = ref('')
const redeeming = ref(false)
const redeemError = ref<string | null>(null)
const normalized = computed(() => normalizeRedeemCode(code.value))
const showPreview = computed(() => code.value.trim().length > 0)
watch(code, () => {
  redeemError.value = null
})

async function redeem() {
  redeemError.value = null
  const c = normalized.value
  if (!c) {
    redeemError.value = '兑换码格式不正确，应为 OG-XXXXX-XXXXX-XXXXX-XXXXX'
    return
  }
  redeeming.value = true
  try {
    const res = await billingApi.redeem(c)
    code.value = ''
    if (res.kind === 'plan') {
      // A renewal extends (and returns) a subscription we already list.
      const renewed = (subscriptions.value ?? []).some(s => s.id === res.subscription.id)
      toast.success(renewed ? '套餐已续期' : '套餐已开通', {
        description: `已${renewed ? '续期' : '开通'}套餐「${res.subscription.plan.name}」，有效期至 ${formatDateTime(res.subscription.endsAt)}`,
      })
      void loadSubscriptions()
      return
    }
    wallet.value = res.wallet
    toast.success('兑换成功', { description: `已到账 ${money(res.amount)}，当前余额 ${money(res.wallet.balance)}` })
    if (page.value === 1)
      void loadLedger()
    else
      void router.replace({ query: { ...route.query, page: undefined } })
  }
  catch (err) {
    redeemError.value = isApiError(err) && (REDEEM_ERROR_MESSAGES[err.code] ?? PLAN_ERROR_MESSAGES[err.code])
      ? (REDEEM_ERROR_MESSAGES[err.code] ?? PLAN_ERROR_MESSAGES[err.code])!
      : errorMessage(err)
  }
  finally {
    redeeming.value = false
  }
}

function amountClass(v: string): string {
  const s = amountSign(v)
  return s > 0 ? 'text-success' : s < 0 ? 'text-destructive' : ''
}
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="钱包与订阅" description="每个套餐还剩多少、什么时候重置，以及钱包余额。">
      <template #actions>
        <Button variant="ghost" size="icon-sm" aria-label="刷新" :disabled="walletLoading || ledgerLoading || subsLoading" @click="refresh">
          <RefreshCw :class="walletLoading || ledgerLoading || subsLoading ? 'animate-spin' : ''" />
        </Button>
        <Button size="sm" as-child data-testid="store-link">
          <RouterLink to="/console/store">
            <ShoppingCart />
            购买或升级套餐
          </RouterLink>
        </Button>
      </template>
    </PageHeader>

    <div class="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
      <section class="min-w-0 space-y-4" aria-label="我的套餐">
        <ErrorState v-if="subsError" :error="subsError" @retry="loadSubscriptions" />
        <template v-else-if="subscriptions === null">
          <Skeleton v-for="i in 2" :key="i" class="h-48 w-full rounded-xl" />
        </template>
        <template v-else>
          <SubscriptionCard v-for="s in activeSubs" :key="s.id" :subscription="s" :now="now" :overflow="overflow" store-link @finished="refresh" @quota-changed="loadSubscriptions" />
          <EmptyState
            v-if="!activeSubs.length"
            :icon="Package"
            title="没有生效中的套餐"
            description="没有套餐时，请求从钱包余额扣费。可以购买套餐，或用兑换码开通。"
            class="rounded-xl border"
          />
          <SubscriptionOrder v-if="activeSubs.length > 1" :subscriptions="activeSubs" @saved="loadSubscriptions" />
        </template>
        <!-- Loads on its own: a failed subscription refresh must not take the cards away. -->
        <ResetCardsSection ref="cardsSection" :now="now" @used="loadSubscriptions" />
        <Collapsible v-if="!subsError && pastSubs.length" v-model:open="pastOpen">
          <CollapsibleTrigger as-child>
            <Button variant="ghost" size="sm" class="text-muted-foreground">
              <ChevronDown class="transition-transform" :class="pastOpen ? 'rotate-180' : ''" />
              已过期或已取消（{{ pastSubs.length }}）
            </Button>
          </CollapsibleTrigger>
          <CollapsibleContent>
            <div class="space-y-4 pt-2 opacity-80">
              <SubscriptionCard v-for="s in pastSubs" :key="s.id" :subscription="s" :now="now" />
            </div>
          </CollapsibleContent>
        </Collapsible>
      </section>

      <aside class="bg-card divide-y rounded-xl border" aria-label="钱包与扣费设置">
        <ErrorState v-if="walletError" :error="walletError" class="p-5" @retry="loadWallet" />
        <WalletPanel
          v-else
          :wallet="wallet"
          :details="wallet ? [{ label: '余额', value: money(wallet.balance) }, { label: '进行中请求预留', value: money(wallet.reserved) }] : []"
          title="可用余额 = 余额 − 进行中请求的预留金额"
        />
        <form class="space-y-2 p-5" novalidate @submit.prevent="redeem">
          <label for="redeem-code" class="text-sm font-medium">兑换码</label>
          <div class="flex gap-2">
            <Input id="redeem-code" v-model="code" placeholder="OG-XXXXX-…" class="min-w-0 font-mono uppercase" autocomplete="off" spellcheck="false" :aria-invalid="!!redeemError" />
            <Button type="submit" variant="outline" :disabled="redeeming || !code.trim()">
              <Loader2 v-if="redeeming" class="animate-spin" />
              兑换
            </Button>
          </div>
          <p v-if="redeemError" class="text-destructive text-xs" role="alert">
            {{ redeemError }}
          </p>
          <p v-else-if="showPreview" class="text-muted-foreground text-xs break-all">
            <template v-if="normalized">
              将兑换 <span class="text-foreground font-mono">{{ normalized }}</span>
            </template>
            <template v-else>
              兑换码是 OG 开头加 20 位字符
            </template>
          </p>
          <p v-else class="text-muted-foreground text-xs">
            可充值余额或开通套餐。
          </p>
        </form>
        <div class="space-y-3 p-5" data-testid="overflow-setting">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-sm font-medium">
              套餐额度用完后
            </h2>
            <Loader2 v-if="prefSaving" class="text-muted-foreground size-4 shrink-0 animate-spin" aria-label="正在保存" />
          </div>
          <ErrorState v-if="prefError" :error="prefError" @retry="loadPreferences" />
          <Skeleton v-else-if="overflow === null" class="h-32 w-full" />
          <ChoiceCards
            v-else
            :model-value="overflow"
            label="套餐额度用完后"
            :options="QUOTA_OVERFLOW_OPTIONS"
            :disabled="prefSaving"
            :aria-busy="prefSaving"
            @update:model-value="v => v && setOverflow(v)"
          />
          <p class="text-muted-foreground text-xs">
            单个 API Key 可以另外设置。
          </p>
        </div>
      </aside>
    </div>

    <UsageLimitsCard ref="limitsCard" />

    <Card>
      <CardHeader>
        <CardTitle class="text-base">
          资金流水
        </CardTitle>
      </CardHeader>
      <CardContent class="space-y-4">
        <ErrorState v-if="ledgerError" :error="ledgerError" @retry="loadLedger" />
        <div v-else-if="ledgerLoading && ledger.length === 0" class="space-y-2">
          <Skeleton v-for="i in 5" :key="i" class="h-10 w-full" />
        </div>
        <EmptyState v-else-if="ledger.length === 0" :icon="ReceiptText" title="暂无流水" description="兑换充值或产生费用后，记录会出现在这里。" />
        <div v-else class="overflow-x-auto" :class="ledgerLoading ? 'opacity-60 transition-opacity' : ''">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>时间</TableHead>
                <TableHead>类型</TableHead>
                <TableHead class="text-right">
                  金额
                </TableHead>
                <TableHead class="text-right">
                  变动后余额
                </TableHead>
                <TableHead class="hidden md:table-cell">
                  关联
                </TableHead>
                <TableHead class="hidden sm:table-cell">
                  备注
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="e in ledger" :key="e.id">
                <TableCell class="whitespace-nowrap tabular-nums">
                  {{ formatDateTime(e.createdAt) }}
                </TableCell>
                <TableCell>
                  <Badge :variant="e.kind === 'charge' ? 'outline' : e.kind === 'adjust' ? 'secondary' : 'default'">
                    {{ LEDGER_KIND_LABELS[e.kind as keyof typeof LEDGER_KIND_LABELS] ?? e.kind }}
                  </Badge>
                </TableCell>
                <TableCell class="text-right whitespace-nowrap tabular-nums" :class="amountClass(e.amount)">
                  {{ money(e.amount, { signed: true }) }}
                </TableCell>
                <TableCell class="text-right whitespace-nowrap tabular-nums">
                  {{ money(e.balanceAfter) }}
                </TableCell>
                <TableCell class="hidden md:table-cell">
                  <span class="text-muted-foreground text-xs">{{ REF_TYPE_LABELS[e.refType] ?? e.refType }}</span>
                  <span class="ml-1 font-mono text-xs" :title="e.refId">{{ e.refId.length > 12 ? `${e.refId.slice(0, 12)}…` : e.refId }}</span>
                </TableCell>
                <TableCell class="text-muted-foreground hidden max-w-64 truncate text-xs sm:table-cell" :title="e.note ?? undefined">
                  {{ e.note ?? '—' }}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
        <DataPagination
          v-if="!ledgerError && total > 0"
          :page="page"
          :page-size="PAGE_SIZE"
          :total="total"
          :disabled="ledgerLoading"
          @update:page="(p) => router.replace({ query: { ...route.query, page: p > 1 ? String(p) : undefined } })"
        />
      </CardContent>
    </Card>
  </div>
</template>

<script setup lang="ts">
import type { AdminReferralRebate, ReferralInfo, ReferralRebate } from '@/lib/types'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Coins, Flame, Gift, Info, Link2, RefreshCw, UserPlus } from '@lucide/vue'
import BindReferralDialog from './BindReferralDialog.vue'
import { benefitsApi, campaignRewardTitle, campaignState, type PublicCampaign } from '@/lib/benefits'
import CampaignManager from '@/views/benefits/CampaignManager.vue'
import CopyButton from '@/components/CopyButton.vue'
import DataPagination from '@/components/DataPagination.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import PageHeader from '@/components/PageHeader.vue'
import StatStrip from '@/components/StatStrip.vue'
import StatTile from '@/components/StatTile.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useCurrency } from '@/composables/useCurrency'
import { billingApi } from '@/lib/endpoints'
import { formatDateTime } from '@/lib/format'
import { FALLBACK_CURRENCY } from '@/lib/money'
import { isAbortError, queryInt } from '@/lib/query'
import { formatRate, referralRuleText } from '@/lib/referral'
import { useAuthStore } from '@/stores/auth'

const PAGE_SIZE = 20

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const { currency, money } = useCurrency()
const manageSpark = ref(false)
const bindingOpen = ref(false)
const tiers = ref<PublicCampaign[]>([])
const claims = ref<Record<string, number>>({})
const sparkError = ref<unknown>(null)
async function loadSpark() {
  sparkError.value = null
  try {
    const list = await benefitsApi.list()
    const active = list.items.filter(c => c.minPaidInvitees && campaignState(c) !== '已结束')
    claims.value = active.length ? (await benefitsApi.claims()).counts : {}
    tiers.value = active.sort((a, b) => (a.minPaidInvitees ?? 0) - (b.minPaidInvitees ?? 0))
  }
  catch (err) { sparkError.value = err }
}

// ---------- referral info ----------
const info = ref<ReferralInfo | null>(null)
const infoLoading = ref(false)
const infoError = ref<unknown>(null)
async function loadInfo() {
  void loadSpark()
  infoLoading.value = true
  infoError.value = null
  try {
    info.value = await billingApi.referral()
  }
  catch (err) {
    infoError.value = err
  }
  finally {
    infoLoading.value = false
  }
}
const invitees = computed(() => info.value?.invitees ?? [])

// ---------- rebates ----------
const page = computed(() => queryInt(route.query.page, 1))
const canViewAll = computed(() => auth.can('billing.manage'))
const showAll = computed(() => canViewAll.value && route.query.scope === 'all')
watch(showAll, (all) => {
  if (!all && !info.value)
    void loadInfo()
}, { immediate: true })
function setScope(all: boolean) {
  void router.replace({ query: { ...route.query, scope: all ? 'all' : undefined, page: undefined } })
}
const rebates = ref<(ReferralRebate | AdminReferralRebate)[]>([])
const total = ref(0)
const rebatesLoading = ref(false)
const rebatesError = ref<unknown>(null)
let controller: AbortController | null = null
async function loadRebates() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  rebates.value = []
  total.value = 0
  rebatesLoading.value = true
  rebatesError.value = null
  try {
    const list = showAll.value ? billingApi.adminReferralRebates : billingApi.referralRebates
    const res = await list({ page: page.value, pageSize: PAGE_SIZE }, ctrl.signal)
    if (ctrl.signal.aborted)
      return
    rebates.value = res.items ?? []
    total.value = res.total ?? 0
  }
  catch (err) {
    if (!ctrl.signal.aborted && !isAbortError(err))
      rebatesError.value = err
  }
  finally {
    if (controller === ctrl)
      rebatesLoading.value = false
  }
}
watch([page, showAll], loadRebates, { immediate: true })
onBeforeUnmount(() => controller?.abort())

function refresh() {
  if (!showAll.value)
    void loadInfo()
  void loadRebates()
}
function onBound() {
  if (showAll.value && page.value === 1)
    void loadRebates()
  else
    setScope(true)
  void loadInfo()
}
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="邀请返利" description="分享你的邀请链接，好友注册后用兑换码充值，你将获得余额返利。" class="sm:flex-wrap [&>div:last-child]:max-w-full">
      <template #badge>
        <Badge v-if="info && !showAll" variant="outline" :class="info.enabled ? 'border-success/40 text-success' : 'text-muted-foreground'">
          {{ info.enabled ? '返利进行中' : '返利未开启' }}
        </Badge>
      </template>
      <template #actions>
        <Button v-if="canViewAll" variant="outline" size="sm" data-testid="bind-referral" @click="bindingOpen = true">
          <UserPlus />补绑定与补发
        </Button>
        <Button v-if="canViewAll" variant="outline" size="sm" @click="manageSpark = true">
          <Flame />管理星火计划
        </Button>
        <Button variant="outline" size="sm" :disabled="infoLoading || rebatesLoading" @click="refresh">
          <RefreshCw :class="infoLoading || rebatesLoading ? 'animate-spin' : ''" />
          刷新
        </Button>
      </template>
    </PageHeader>
    <BindReferralDialog v-if="canViewAll" v-model:open="bindingOpen" @done="onBound" />
    <CampaignManager v-if="canViewAll" v-model:open="manageSpark" :start-with-create="false" spark @saved="loadSpark" />

    <div v-if="canViewAll" class="flex gap-2" role="group" aria-label="返利记录范围">
      <Button size="sm" :variant="showAll ? 'outline' : 'default'" :aria-pressed="!showAll" @click="setScope(false)">
        我的返利
      </Button>
      <Button size="sm" :variant="showAll ? 'default' : 'outline'" :aria-pressed="showAll" @click="setScope(true)">
        全站返利
      </Button>
    </div>
    <ErrorState v-if="!showAll && infoError" :error="infoError" @retry="loadInfo" />
    <template v-else-if="!showAll">
      <div
        v-if="info && !info.enabled"
        role="status"
        class="bg-muted/50 flex gap-2 rounded-xl border p-4 text-sm"
        data-testid="referral-disabled"
      >
        <Info class="text-muted-foreground mt-0.5 size-4 shrink-0" />
        <span>邀请返利活动暂未开启，邀请关系仍会记录。</span>
      </div>

      <Card>
        <CardHeader>
          <CardTitle class="flex items-center gap-2 text-base">
            <Link2 class="size-4" />
            我的邀请链接
          </CardTitle>
          <CardDescription v-if="info" data-testid="referral-rule">
            {{ referralRuleText(info, money) }}
          </CardDescription>
          <Skeleton v-else class="h-4 w-72 max-w-full" />
        </CardHeader>
        <CardContent class="space-y-3">
          <Skeleton v-if="!info" class="h-9 w-full" />
          <div v-else class="flex gap-2">
            <Input :model-value="info.link" readonly class="font-mono text-xs" aria-label="邀请链接" data-testid="invite-link" @focus="(e: FocusEvent) => (e.target as HTMLInputElement).select()" />
            <CopyButton :value="info.link" label="复制链接" show-label variant="outline" size="default" />
          </div>
          <ul class="text-muted-foreground list-disc space-y-1 pl-4 text-xs">
            <li v-if="info">
              邀请码：<span class="text-foreground font-mono">{{ info.code }}</span>
            </li>
            <li>只有通过链接<strong class="text-foreground">首次注册</strong>的新用户会与你绑定，已有账号登录不会绑定；绑定后永久有效。</li>
            <li>仅好友兑换<strong class="text-foreground">余额兑换码</strong>时返利；套餐兑换码、余额购买套餐、管理员调整与注册赠送不返利。</li>
            <li v-if="info">
              当前返利比例 {{ formatRate(info.rate) }}，返利直接计入你的钱包余额。
            </li>
          </ul>
        </CardContent>
      </Card>

      <StatStrip columns="sm:grid-cols-2">
        <StatTile label="已邀请好友" :value="info ? String(info.invitedCount) : '—'" :loading="!info" />
        <StatTile label="累计返利" :value="info ? money(info.rebateTotal) : '—'" :loading="!info" />
      </StatStrip>

      <ErrorState v-if="sparkError" :error="sparkError" @retry="loadSpark" />
      <Card v-else-if="tiers.length && info">
        <CardHeader>
          <CardTitle class="flex items-center gap-2 text-base">
            <Flame class="size-4" />星火计划 · 有效直邀 {{ info.paidInvitees }} 人
          </CardTitle>
          <CardDescription>
            只统计给你带来过到账返利的直邀好友，同一人多次充值只计一次。各档可累计，每档限领一次。新增返利后自动发奖，未到账可查看活动并领取。
          </CardDescription>
        </CardHeader>
        <CardContent class="divide-y">
          <div v-for="tier in tiers" :key="tier.id" class="flex flex-wrap items-center justify-between gap-3 py-3 text-sm">
            <div>
              <p class="font-medium">
                {{ tier.title }} · 满 {{ tier.minPaidInvitees }} 人
              </p>
              <p class="text-muted-foreground">
                {{ campaignRewardTitle(tier) }}
              </p>
            </div>
            <Button as-child variant="outline" size="sm">
              <RouterLink :to="`/benefits/${tier.id}`">
                {{ claims[tier.id] ? '已发放' : campaignState(tier) !== '进行中' ? campaignState(tier) : info.paidInvitees >= (tier.minPaidInvitees ?? 0) ? '查看领取条件' : '还差 ' + ((tier.minPaidInvitees ?? 0) - info.paidInvitees) + ' 人' }}
              </RouterLink>
            </Button>
          </div>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle class="text-base">
            我邀请的好友
          </CardTitle>
          <CardDescription>最近 50 位通过你的链接注册的用户（名称已脱敏）。</CardDescription>
        </CardHeader>
        <CardContent>
          <div v-if="!info" class="space-y-2">
            <Skeleton v-for="i in 3" :key="i" class="h-10 w-full" />
          </div>
          <EmptyState v-else-if="invitees.length === 0" :icon="Gift" title="还没有邀请到好友" description="复制上方链接分享给好友，好友注册后会出现在这里。" />
          <div v-else class="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>好友</TableHead>
                  <TableHead>注册时间</TableHead>
                  <TableHead class="text-right">
                    为你带来的返利
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="(u, i) in invitees" :key="`${u.joinedAt}-${i}`">
                  <TableCell>{{ u.displayName }}</TableCell>
                  <TableCell class="whitespace-nowrap tabular-nums">
                    {{ formatDateTime(u.joinedAt) }}
                  </TableCell>
                  <TableCell class="text-right whitespace-nowrap tabular-nums">
                    {{ money(u.rebateTotal) }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
    </template>

    <Card>
      <CardHeader>
        <CardTitle class="text-base">
          返利记录
        </CardTitle>
        <CardDescription>每笔返利同时记入「钱包与订阅」的资金流水（倒序）。</CardDescription>
      </CardHeader>
      <CardContent class="space-y-4">
        <ErrorState v-if="rebatesError" :error="rebatesError" @retry="loadRebates" />
        <div v-else-if="rebatesLoading && rebates.length === 0" class="space-y-2">
          <Skeleton v-for="i in 3" :key="i" class="h-10 w-full" />
        </div>
        <EmptyState v-else-if="rebates.length === 0" :icon="Coins" title="暂无返利记录" description="好友使用兑换码充值后，返利记录会出现在这里。" />
        <div v-else class="overflow-x-auto" :class="rebatesLoading ? 'opacity-60 transition-opacity' : ''">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>到账时间</TableHead>
                <TableHead v-if="showAll">
                  邀请人
                </TableHead>
                <TableHead>受邀人</TableHead>
                <TableHead class="text-right">
                  充值金额
                </TableHead>
                <TableHead class="text-right">
                  返利比例
                </TableHead>
                <TableHead class="text-right">
                  实际返利
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="r in rebates" :key="r.id">
                <TableCell class="whitespace-nowrap tabular-nums">
                  {{ formatDateTime(r.createdAt) }}
                </TableCell>
                <TableCell v-if="showAll && 'inviterId' in r" :title="r.inviterId">
                  {{ r.inviterName }}
                </TableCell>
                <TableCell :title="'inviteeId' in r ? r.inviteeId : undefined">
                  {{ r.inviteeName }}
                </TableCell>
                <TableCell class="text-right whitespace-nowrap tabular-nums">
                  {{ showAll ? (currency ?? FALLBACK_CURRENCY).symbol + r.recharge : money(r.recharge) }}
                </TableCell>
                <TableCell class="text-right tabular-nums">
                  {{ showAll ? r.rate + '%' : formatRate(r.rate) }}
                </TableCell>
                <TableCell class="text-right whitespace-nowrap text-success tabular-nums">
                  {{ showAll ? '+' + (currency ?? FALLBACK_CURRENCY).symbol + r.rebate : money(r.rebate, { signed: true }) }}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
        <DataPagination
          v-if="!rebatesError && total > 0"
          :page="page"
          :page-size="PAGE_SIZE"
          :total="total"
          :disabled="rebatesLoading"
          @update:page="(p) => router.replace({ query: { ...route.query, page: p > 1 ? String(p) : undefined } })"
        />
      </CardContent>
    </Card>
  </div>
</template>

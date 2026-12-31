<script setup lang="ts">
import { topicClaimKey } from './topicClaim'
import { computed, provide, ref, watch, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import { toast } from 'vue-sonner'
import { askConfirm } from '@/composables/useConfirm'
import AppLogo from '@/components/AppLogo.vue'
import ThemeToggle from '@/components/layout/ThemeToggle.vue'
import { Share2 } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { pageApi, type RecordPage, type Progress } from '@/lib/benefitPages'
import { campaignRewardTitle, benefitsApi, type PublicCampaign } from '@/lib/benefits'
import { billingApi } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'
import type { PurchaseOptions, ReferralInfo, ReferralRebate } from '@/lib/types'
import { useAuthStore } from '@/stores/auth'
import type { AnnualReport, ReportLines } from '@/lib/annualReport'
import ReportStory from './ReportStory.vue'
import TopicCanvas from './TopicCanvas.vue'
const route = useRoute(),
  auth = useAuthStore()
const topic = ref<RecordPage>(),
  campaigns = ref<PublicCampaign[]>([]),
  claims = ref<Awaited<ReturnType<typeof benefitsApi.claims>>>()
const options = ref<PurchaseOptions>(),
  referral = ref<ReferralInfo>(),
  progress = ref<Progress>(),
  rebates = ref<ReferralRebate[]>([])
const report = ref<AnnualReport>(),
  lines = ref<ReportLines>()
const error = ref(''),
  warning = ref('')
let expiry: ReturnType<typeof setTimeout> | undefined
let generation = 0
const pending = ref('')
const keys = new Map<string, string>()
provide(topicClaimKey, { member: computed(() => auth.isAuthenticated), pending, claims, claim })
async function claim(c: PublicCampaign) {
  const record = topic.value
  if (!record || !auth.isAuthenticated || !claims.value || pending.value || c.automatic) return
  if (Number(c.price) > 0) {
    const price = c.price
    if (!await askConfirm({ title: '确认支付 $' + price + '？', description: '领取「' + c.title + '」，从钱包余额扣除。', confirmText: '支付并领取' })) return
    // The page may have moved on while the question was open.
    if (topic.value !== record || pending.value || c.price !== price) return
  }
  const id = generation
  const key = keys.get(c.id) ?? crypto.randomUUID()
  keys.set(c.id, key)
  pending.value = c.id
  try {
    await benefitsApi.claim(c.id, key, c.price)
    if (id !== generation) return
    keys.delete(c.id)
    const counts = claims.value.counts
    counts[c.id] = (counts[c.id] ?? 0) + 1
    toast.success('已领取 ' + campaignRewardTitle(c))
  } catch (e) {
    if (id !== generation) return
    toast.error(errorMessage(e))
  } finally {
    if (id === generation) {
      const [status, events, personal, store] = await Promise.allSettled([
        benefitsApi.claims(), benefitsApi.list(), pageApi.progress(record.slug), billingApi.purchaseOptions(),
      ])
      if (id === generation) {
        pending.value = ''
        if (status.status === 'fulfilled') claims.value = status.value
        if (events.status === 'fulfilled') campaigns.value = events.value.items
        if (personal.status === 'fulfilled') progress.value = personal.value
        if (store.status === 'fulfilled') options.value = store.value
        if ([status, events, personal, store].some(r => r.status === 'rejected'))
          warning.value = '部分领取信息未能刷新，请刷新页面核对。'
      }
    }
  }
}
onUnmounted(() => {
  generation++
  clearTimeout(expiry)
})
watch(
  () => [route.params.slug, auth.user?.id],
  async () => {
    const id = ++generation
    pending.value = ''
    keys.clear()
    clearTimeout(expiry)
    topic.value = undefined
    claims.value = undefined
    options.value = undefined
    referral.value = undefined
    progress.value = undefined
    rebates.value = []
    report.value = undefined
    lines.value = undefined
    error.value = ''
    warning.value = ''
    try {
      const [records, events] = await Promise.all([pageApi.list(), benefitsApi.list()])
      if (id !== generation) return
      const record = records.items.find((x) => x.slug === route.params.slug)
      if (!record) {
        error.value = '专题尚未开放或已结束'
        return
      }
      topic.value = record
      campaigns.value = events.items
      document.title = record.page.title
      const end = record.page.endsAt
      if (end) {
        const check = () => {
          const ms = Date.parse(end) - Date.now()
          if (ms <= 0) {
            topic.value = undefined
            error.value = '专题已结束'
          } else expiry = setTimeout(check, Math.min(ms, 86400000))
        }
        check()
      }
      if (!auth.isAuthenticated) return
      if (record.page.report) {
        const { year, model } = record.page.report
        pageApi.report(year).then(
          (r) => { if (id === generation) report.value = r },
          (e) => { if (id === generation) warning.value = errorMessage(e) },
        )
        // The built-in lines are on screen until (and unless) the model's arrive.
        if (model) pageApi.words(record.slug).then((r) => { if (id === generation) lines.value = r.lines }, () => {})
      }
      const [status, personal, store, invites, rows] = await Promise.allSettled([
        benefitsApi.claims(),
        pageApi.progress(record.slug),
        billingApi.purchaseOptions(),
        billingApi.referral(),
        record.page.blocks.some((b) => b.kind === 'rebates')
          ? billingApi.referralRebates({ page: 1, pageSize: 10 })
          : undefined,
      ])
      if (id !== generation) return
      if (status.status === 'fulfilled') claims.value = status.value
      if (personal.status === 'fulfilled') progress.value = personal.value
      if (store.status === 'fulfilled') options.value = store.value
      if (invites.status === 'fulfilled') referral.value = invites.value
      if (rows.status === 'fulfilled') rebates.value = rows.value?.items ?? []
      if ([status, personal, store, invites, rows].some((x) => x.status === 'rejected'))
        warning.value = '部分个人数据未能加载，请刷新后重试。'
    } catch (e) {
      if (id === generation) error.value = errorMessage(e)
    }
  },
  { immediate: true },
)
async function share() {
  try {
    await navigator.clipboard.writeText(location.href)
    toast.success('专题链接已复制')
  } catch {
    toast.error('请复制浏览器地址栏链接')
  }
}
</script>
<template>
  <main class="min-h-svh">
    <ReportStory
      v-if="topic?.page.report"
      class="!h-svh"
      :page="topic.page"
      :campaigns="campaigns"
      :member="auth.isAuthenticated"
      :report="report"
      :lines="lines"
      :loading="!warning"
      :name="auth.user?.displayName"
      :progress="progress"
      :invited="referral?.paidInvitees"
      :counts="claims?.counts"
      :available="claims?.available"
    >
      <template #nav>
        <nav class="mx-auto flex w-full max-w-[1120px] items-center gap-1 px-4 pt-4 text-white sm:px-10">
          <RouterLink to="/" class="mr-auto min-w-0 truncate">
            <AppLogo />
          </RouterLink>
          <Button as-child variant="ghost" size="sm" class="hover:bg-white/15 hover:text-white">
            <RouterLink to="/console/benefits">
              活动中心
            </RouterLink>
          </Button>
          <Button variant="ghost" size="sm" class="hover:bg-white/15 hover:text-white" @click="share">
            <Share2 />分享
          </Button>
        </nav>
        <p v-if="warning" role="alert" class="mx-auto mt-3 w-full max-w-[1120px] px-4 text-sm sm:px-10">
          {{ warning }}
        </p>
      </template>
    </ReportStory>
    <TopicCanvas
      v-else-if="topic"
      :page="topic.page"
      :campaigns="campaigns"
      :member="auth.isAuthenticated"
      :counts="claims?.counts"
      :recharge-totals="claims?.rechargeTotals"
      :available="claims?.available"
      :name="auth.user?.displayName"
      :balance="options?.available"
      :plan="options?.subscriptions?.map((s) => s.planName).join('、') || '—'"
      :plans="options?.plans"
      :progress="progress"
      :referral="referral"
      :rebates="rebates"
    >
      <template #nav>
        <nav class="text-foreground relative mx-auto flex w-full max-w-[1120px] items-center gap-1 px-4 pt-4 sm:px-10">
          <RouterLink to="/" class="mr-auto min-w-0 truncate">
            <AppLogo />
          </RouterLink>
          <Button as-child variant="ghost" size="sm">
            <RouterLink to="/console/benefits">
              活动中心
            </RouterLink>
          </Button>
          <Button variant="ghost" size="sm" @click="share">
            <Share2 />分享
          </Button>
          <ThemeToggle />
        </nav>
        <p v-if="warning" role="alert" class="relative mx-auto mt-3 w-full max-w-[1120px] px-4 text-sm sm:px-10">
          {{ warning }}
        </p>
      </template>
    </TopicCanvas>
    <template v-else>
      <nav class="mx-auto flex max-w-[1120px] items-center px-4 pt-4 sm:px-10">
        <RouterLink to="/" class="mr-auto min-w-0 truncate">
          <AppLogo />
        </RouterLink>
        <Button as-child variant="ghost" size="sm">
          <RouterLink to="/console/benefits">
            活动中心
          </RouterLink>
        </Button>
        <ThemeToggle />
      </nav>
      <p class="text-muted-foreground px-4 py-28 text-center" role="status">
        {{ error || '加载专题中…' }}
      </p>
    </template>
  </main>
</template>

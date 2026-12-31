<script setup lang="ts">
import TopicClaim from './TopicClaim.vue'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import type { Block, Progress, Topic } from '@/lib/benefitPages'
import type { PublicCampaign } from '@/lib/benefits'
import type { PurchaseOption, ReferralInfo, ReferralRebate } from '@/lib/types'
import { computed, ref, onBeforeUnmount } from 'vue'
import { blockAllowed, campaignTiers, cells, formatCountdown, interpolate, levels, linked, pageFacts, sampleCampaigns, targets } from '@/lib/benefitPages'
import { campaignState, formatBenefitDate, campaignRewardTitle, rewardParts } from '@/lib/benefits'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import TopicHero from './TopicHero.vue'
import TopicRewards from './TopicRewards.vue'
import {
  ArrowUpRight,
  Clock3,
  Check,
  Gift,
  TreePine,
  Coins,
  Flame,
  Orbit,
  Star,
} from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
const props = defineProps<{
  page: Topic
  campaigns: PublicCampaign[]
  member: boolean
  preview?: boolean
  name?: string
  balance?: string
  plan?: string
  progress?: Progress
  referral?: ReferralInfo
  rebates?: ReferralRebate[]
  plans?: PurchaseOption[]
  counts?: Record<string, number>
  rechargeTotals?: Record<string, string>
  available?: Record<string, number>
}>()
const now = ref(Date.now())
const timer = setInterval(() => (now.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(timer))
const selected = ref<Record<number, string>>({})
const ids = computed(() => linked(props.page))
function claimed(id: string) {
  return (props.counts?.[id] ?? 0) > 0
}
function allowed(b: Block) {
  return blockAllowed(b, b.kind === 'campaigns' ? b.ids : ids.value, props)
}
const values = computed(() => {
  const configured = levels(
    props.page.blocks.find((b) => b.kind === 'progress' && b.target !== 'invite')?.text ?? '',
  )
  const thresholds = configured.length || !featured.value ? configured : groups.value.flatMap(({ b }) =>
    campaignTiers(list(b).filter(c => !c.includeHistory), props.page.startsAt).filter(t => !t.invite).map(t => t.threshold),
  ).sort((a, b) => a - b)
  const threshold = thresholds.find((n) => n > Number(props.progress?.recharge))
  return {
    'user.name': props.name ?? '访客',
    'user.balance': props.balance,
    'user.plan': props.plan,
    'invite.count': props.referral?.paidInvitees,
    'invite.reward': props.referral?.rebateTotal,
    'campaign.recharge.total': props.progress?.recharge,
    'campaign.recharge.remaining': props.progress
      ? threshold
        ? (threshold - Number(props.progress.recharge)).toFixed(2)
        : '0'
      : undefined,
    'campaign.reward.total': props.progress
      ? Number(ids.value.reduce((sum, id) => sum + Number(props.progress?.quota[id] ?? 0), 0).toFixed(6))
      : undefined,
    'activity.progress': props.counts ? ids.value.filter(claimed).length : undefined,
    'page.endTime': props.page.endsAt ? formatBenefitDate(props.page.endsAt) : '长期有效',
  }
})
function fill(s: string, b?: Block) {
  const stock = props.campaigns.find((c) => c.id === (b?.ids[0] ?? ids.value[0]))?.stock
  return interpolate(s, { ...values.value, 'activity.stock': stock === -1 ? '不限' : stock })
}
function list(b: Block) {
  if (sampled(b)) return sampleCampaigns(b)
  return b.ids.flatMap((id) => props.campaigns.filter((c) => c.id === id))
}
/** The editor shows a block at work before any activity is linked to it. */
function sampled(b: Block) {
  return !!props.preview && !b.ids.length
}
function achieved(b: Block) {
  return b.target === 'invite' ? props.referral?.paidInvitees : Number(props.progress?.recharge)
}
const showRewards = ref(false)
const received = computed(() => props.campaigns.filter((c) => ids.value.includes(c.id) && claimed(c.id)))
const featured = computed(() => props.page.layout === 'featured')
const icons: Record<string, typeof Gift> = {
  gift: Gift,
  tree: TreePine,
  coins: Coins,
  flame: Flame,
  orbit: Orbit,
  star: Star,
}
const groups = computed(() =>
  props.page.blocks.flatMap((b, i) =>
    b.kind === 'campaigns' && allowed(b) && (props.preview || list(b).length) ? [{ b, i }] : [],
  ),
)
const tab = ref('')
const active = computed(
  () =>
    groups.value.find((g) => String(g.i) === tab.value) ??
    groups.value.find((g) => g.b.defaultTab) ??
    groups.value[0],
)
const facts = computed(() => pageFacts(
  props.preview && !ids.value.length ? groups.value.flatMap(({ b }) => list(b)) : props.campaigns.filter((c) => ids.value.includes(c.id)),
))
const rewards = ref<HTMLElement[]>()
function toRewards() {
  rewards.value?.[0]?.scrollIntoView({ behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' })
}
const countdown = computed(() => formatCountdown(props.page.endsAt, now.value))
</script>
<template>
  <article
    class="topic w-full min-w-0 break-words"
    :style="{
      '--accent-page': page.color,
      '--gap-page': page.gap + 'px',
      '--round-page': page.radius + 'px',
    }"
  >
    <TopicHero
      :page="page"
      :title="fill(page.title)"
      :summary="fill(page.summary)"
      :badge="fill(page.badge || '')"
      :now="now"
      :facts="featured ? facts : []"
      :overlap="featured && groups.length > 0 && page.blocks[0]?.kind === 'campaigns'"
    >
      <template #nav>
        <slot name="nav" />
      </template>
      <template v-if="featured && groups.length" #action>
        <Button v-if="!member && !preview" as-child size="lg" class="bg-white px-6 text-black hover:bg-white/90">
          <RouterLink :to="{ path: '/login', query: { redirect: $route.fullPath } }">
            登录后参与
          </RouterLink>
        </Button>
        <Button v-else size="lg" class="bg-white px-6 text-black hover:bg-white/90" @click="toRewards">
          看看奖励
        </Button>
      </template>
    </TopicHero>
    <div class="body" :class="{ lift: featured && groups.length && page.blocks[0]?.kind === 'campaigns' }">
      <template v-for="(b, i) in page.blocks" :key="i">
        <section v-if="featured && i === groups[0]?.i && active" ref="rewards" class="sheet">
          <Tabs
            v-if="groups.length > 1"
            :model-value="String(active.i)"
            class="chapters"
            @update:model-value="tab = String($event)"
          >
            <TabsList variant="line" class="switcher">
              <TabsTrigger v-for="group in groups" :key="group.i" :value="String(group.i)">
                <component :is="icons[group.b.icon || 'gift']" /><span>{{ fill(group.b.title, group.b) || '活动 ' + (group.i + 1) }}</span>
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <div class="inside">
            <p v-if="sampled(active.b)" class="bg-muted text-muted-foreground mb-5 rounded-lg px-4 py-2.5 text-sm">
              以下为示例奖励。在左侧选中「{{ active.b.title || '关联活动' }}」区块并关联活动后替换，未关联的区块不会对用户显示。
            </p>
            <TopicRewards
              v-if="list(active.b).length"
              :key="active.i"
              :title="fill(active.b.title, active.b)"
              :items="list(active.b)"
              :display="active.b.display"
              :start="page.startsAt"
              :counts="counts"
              :available="available"
              :recharge="preview ? progress?.recharge : rechargeTotals?.[list(active.b)[0]!.id]"
              :invited="preview ? 4 : referral?.paidInvitees"
              :member="member"
              :now="now"
              :preview="preview"
            />
            <p v-else class="text-muted-foreground text-sm">
              关联的活动暂未发布
            </p>
          </div>
        </section>
        <section v-else-if="featured && b.kind === 'stats' && allowed(b)" class="mine">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2>{{ fill(b.title, b) }}</h2>
            <Button v-if="member && counts && ids.length" variant="ghost" size="sm" @click="showRewards = true">
              奖励明细<ArrowUpRight />
            </Button>
          </div>
          <dl>
            <div v-for="(row, j) in cells(b.text)" :key="j">
              <dt class="text-muted-foreground text-sm">
                {{ fill(row[0] ?? '', b) }}
              </dt>
              <dd>{{ fill(row[1] ?? '', b) }}</dd>
            </div>
          </dl>
        </section>
        <section
          v-else-if="allowed(b) && !(featured && b.kind === 'campaigns')"
          :style="{ '--cols': b.columns }"
        >
          <h2 v-if="b.title && b.kind !== 'button'">
            {{ fill(b.title, b) }}
          </h2>
          <div v-if="b.kind === 'text'" class="max-w-[42em] space-y-2 text-base leading-8">
            <div
              v-for="(line, j) in b.text.split('\n')"
              :key="j"
              :class="{ 'pt-3 text-lg font-semibold': line.startsWith('## ') }"
            >
              <template v-for="(part, k) in line.replace(/^## /, '').replace(/^- /, '• ').split('**')" :key="k">
                <strong v-if="k % 2">{{ fill(part, b) }}</strong><template v-else>
                  {{ fill(part, b) }}
                </template>
              </template>
            </div>
          </div>
          <div
            v-else-if="b.kind === 'timer'"
            class="panel flex items-center gap-3 text-3xl font-semibold tabular-nums"
          >
            <Clock3 class="size-5" />{{ countdown }}
          </div>
          <div v-else-if="b.kind === 'stats'" class="tiles">
            <div v-for="(row, j) in cells(b.text)" :key="j" class="panel">
              <div class="text-muted-foreground text-sm">
                {{ fill(row[0] ?? '', b) }}
              </div>
              <div class="mt-2 text-3xl font-semibold tabular-nums">
                {{ fill(row[1] ?? '', b) }}
              </div>
            </div>
          </div>
          <div v-else-if="b.kind === 'campaigns'">
            <Tabs
              v-if="b.tabs && list(b).length"
              :model-value="selected[i] ?? list(b)[0]?.id"
              class="mb-3 overflow-auto"
              @update:model-value="selected[i] = String($event)"
            >
              <TabsList>
                <TabsTrigger v-for="c in list(b)" :key="c.id" :value="c.id">
                  {{ c.title }}
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <div :class="b.tabs ? '' : 'tiles'">
              <div
                v-for="c in list(b).filter((c) => !b.tabs || c.id === (selected[i] ?? list(b)[0]?.id))"
                :key="c.id"
                class="panel flex min-w-0 flex-col gap-3"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <h3 class="font-semibold">
                    {{ c.title }}
                  </h3>
                  <span class="bg-muted rounded-full px-2 py-1 text-xs">{{
                    claimed(c.id) ? '已领取' : available?.[c.id] ? '已达标' : campaignState(c, now)
                  }}</span>
                </div>
                <div>
                  <b class="tone block text-3xl font-bold tracking-tight">{{ rewardParts(c).big }}</b>
                  <span class="text-muted-foreground text-sm">{{ rewardParts(c).small }}</span>
                </div>
                <p class="text-muted-foreground flex-1 whitespace-pre-line text-sm leading-6">
                  {{ c.description }}
                </p>
                <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
                  <span>{{ c.stock >= 0 ? '剩余 ' + c.stock + ' 份' : '不限量' }} ·
                    {{ c.automatic ? '自动发放' : '自行领取' }}</span>
                  <TopicClaim :campaign="c" :now="now" />
                </div>
              </div>
            </div>
            <p v-if="!list(b).length" class="text-muted-foreground text-sm">
              {{ preview ? '请选择关联活动' : '活动暂未开放' }}
            </p>
          </div>
          <div v-else-if="b.kind === 'progress'" class="panel">
            <div class="mb-4 text-sm">
              {{ b.target === 'invite' ? '有效直邀' : '累计充值' }}
              {{ Number.isFinite(achieved(b)) ? achieved(b) : '—' }} {{ b.target === 'invite' ? '人' : '元' }}
            </div>
            <ol class="flex overflow-x-auto">
              <li
                v-for="n in levels(b.text)"
                :key="n"
                class="flex-1 border-t-4 px-3 pt-2 text-center text-sm tabular-nums whitespace-nowrap"
                :class="{ reached: Number(achieved(b)) >= n }"
              >
                <span class="inline-flex items-center gap-1"><Check
                  v-if="Number(achieved(b)) >= n"
                  class="size-4"
                />{{ n }}</span>
              </li>
            </ol>
          </div>
          <div v-else-if="b.kind === 'table' || b.kind === 'rebates'" class="panel overflow-x-auto">
            <table class="w-full text-left text-sm whitespace-nowrap">
              <tbody>
                <tr
                  v-for="(row, j) in b.kind === 'table'
                    ? cells(b.text)
                    : [
                      ['到账时间', '好友', '返利'],
                      ...(rebates ?? []).map((r) => [
                        formatBenefitDate(r.createdAt),
                        r.inviteeName,
                        '$' + r.rebate,
                      ]),
                    ]"
                  :key="j"
                  :class="j ? 'border-t' : 'font-semibold'"
                >
                  <td v-for="(cell, k) in row" :key="k" class="py-2 pr-5">
                    {{ b.kind === 'table' ? fill(cell, b) : cell }}
                  </td>
                </tr>
              </tbody>
            </table>
            <p v-if="b.kind === 'rebates' && !rebates?.length" class="text-muted-foreground py-3 text-sm">
              暂无返利记录
            </p>
          </div>
          <div v-else-if="b.kind === 'faq'" class="border-y">
            <Accordion type="multiple">
              <AccordionItem v-for="(row, j) in cells(b.text)" :key="j" :value="String(j)">
                <AccordionTrigger class="py-5 text-base">
                  {{ fill(row[0] ?? '', b) }}
                </AccordionTrigger>
                <AccordionContent class="text-muted-foreground max-w-[42em] text-[15px] leading-7">
                  {{ fill(row.slice(1).join('|'), b) }}
                </AccordionContent>
              </AccordionItem>
            </Accordion>
          </div>
          <Button v-else-if="b.kind === 'button' && Object.hasOwn(targets, b.target)" as-child size="lg" class="fill px-6">
            <RouterLink :to="b.target">
              {{ fill(b.title, b) }}<ArrowUpRight />
            </RouterLink>
          </Button>
          <div v-else-if="b.kind === 'plans'" class="tiles">
            <div
              v-for="p in plans?.filter((p) => b.ids.includes(p.plan.id))"
              :key="p.plan.id"
              class="panel space-y-3"
            >
              <h3 class="font-semibold">
                {{ p.plan.name }}
              </h3>
              <p>${{ p.price }} / {{ p.plan.duration }}</p>
              <Button as-child>
                <RouterLink :to="'/console/store?plan=' + p.plan.id">
                  去购买
                </RouterLink>
              </Button>
            </div>
            <RouterLink v-if="!member" to="/login" class="text-sm underline">
              登录后查看套餐
            </RouterLink>
          </div>
        </section>
      </template>
    </div>
    <Dialog v-model:open="showRewards">
      <DialogContent class="max-h-[85dvh] overflow-y-auto">
        <DialogTitle>我的奖励</DialogTitle>
        <DialogDescription>本专题已领取的活动奖励</DialogDescription>
        <p v-if="!received.length" class="text-sm">
          暂无领取记录
        </p>
        <div
          v-for="c in received"
          :key="c.id"
          class="flex flex-wrap justify-between gap-2 border-t pt-3 text-sm"
        >
          <span>{{ c.title }} × {{ counts?.[c.id] }}</span><b>{{ campaignRewardTitle(c) }}</b>
        </div>
      </DialogContent>
    </Dialog>
  </article>
</template>
<style scoped>
.topic {
  /* The page colour is free, so keep it readable as text and under white text. */
  --tone: oklch(from var(--accent-page) clamp(0.36, l, 0.5) c h);
  --tone-fill: oklch(from var(--accent-page) clamp(0.3, l, 0.5) c h);
  --track: color-mix(in oklab, var(--foreground) 14%, var(--card));
  container-type: inline-size;
}
:global(.dark .topic) {
  --tone: oklch(from var(--accent-page) clamp(0.78, l, 0.86) min(c, 0.13) h);
  --tone-fill: oklch(from var(--accent-page) clamp(0.42, l, 0.5) c h);
}
.body {
  display: grid;
  max-width: 1120px;
  grid-template-columns: minmax(0, 1fr);
  gap: max(var(--gap-page), 28px);
  margin-inline: auto;
  padding: 32px 16px 72px;
}
.lift {
  position: relative;
  margin-top: -150px;
  padding-top: 0;
}
h2 {
  margin-bottom: 16px;
  font-size: 22px;
  font-weight: 600;
  letter-spacing: -0.01em;
}
.sheet {
  min-width: 0;
  scroll-margin-top: 16px;
  overflow: hidden;
  border: 1px solid var(--border);
  border-radius: var(--round-page);
  background: var(--card);
  box-shadow: 0 24px 60px -30px rgb(4 8 20 / 45%);
}
.inside {
  padding: 24px 18px 20px;
}
.chapters {
  overflow-x: auto;
  border-bottom: 1px solid var(--border);
  scrollbar-width: none;
}
.switcher {
  width: 100%;
  min-width: max-content;
  height: auto;
  justify-content: flex-start;
  gap: 0;
  padding: 0 6px;
}
.switcher :deep(button) {
  flex: 1 0 auto;
  height: 68px;
  flex-direction: column;
  gap: 5px;
  border-radius: 0;
  padding: 0 11px;
  font-size: 14px;
}
.switcher :deep(button)::after {
  bottom: 0 !important;
  height: 3px !important;
  background: var(--tone);
}
.switcher :deep(button[data-state='active']) {
  color: var(--tone);
}
.mine {
  border-radius: var(--round-page);
  background: color-mix(in oklab, var(--tone) 8%, var(--background));
  padding: 24px 20px;
}
.mine h2 {
  margin: 0;
}
.mine dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(118px, 1fr));
  gap: 18px;
  margin-top: 18px;
}
.mine dd {
  margin-top: 4px;
  font-size: 30px;
  font-weight: 650;
  line-height: 1.2;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}
.panel {
  min-width: 0;
  border: 1px solid var(--border);
  border-radius: var(--round-page);
  background: var(--card);
  padding: 20px;
}
.tone {
  color: var(--tone);
}
.fill {
  background: var(--tone-fill);
  color: #fff;
}
.reached {
  border-color: var(--tone);
  color: var(--tone);
  font-weight: 600;
}
.tiles {
  display: grid;
  gap: 1rem;
  grid-template-columns: minmax(0, 1fr);
}
@container (min-width: 760px) {
  .body {
    padding-inline: 40px;
  }
  .lift {
    margin-top: -84px;
  }
  .inside {
    padding: 34px 36px 26px;
  }
  .tiles {
    grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
  }
  .switcher :deep(button) {
    flex-direction: row;
    gap: 8px;
    font-size: 15px;
  }
  .mine {
    padding: 28px 36px 32px;
  }
  .mine dd {
    font-size: 38px;
  }
}
</style>

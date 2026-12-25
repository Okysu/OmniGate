<script setup lang="ts">
import type { Block, Progress, Topic } from '@/lib/benefitPages'
import type { PublicCampaign } from '@/lib/benefits'
import type { PurchaseOption, ReferralInfo, ReferralRebate } from '@/lib/types'
import { computed, ref, onBeforeUnmount } from 'vue'
import { campaignTiers, cells, formatCountdown, interpolate, levels, linked, targets } from '@/lib/benefitPages'
import { campaignState, formatBenefitDate, campaignRewardTitle } from '@/lib/benefits'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import TopicRewards from './TopicRewards.vue'
import {
  ArrowUpRight,
  ChevronDown,
  Clock3,
  Check,
  Snowflake,
  Gift,
  TreePine,
  Coins,
  Flame,
  Orbit,
  Star,
  Wallet,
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
  const pool = b.kind === 'campaigns' ? b.ids : ids.value
  switch (b.show) {
    case 'guest':
      return !props.member
    case 'member':
      return props.member
    case 'paid':
      return props.progress?.paid
    case 'claimed':
      return pool.some(claimed)
    case 'eligible':
      return pool.some((id) => props.available?.[id])
    case 'unclaimed':
      return props.member && props.counts && !pool.some(claimed)
    default:
      return true
  }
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
  return b.ids.flatMap((id) => props.campaigns.filter((c) => c.id === id))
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
const cover = computed(() => props.page.cover || (props.page.banner === 'winter' ? '/winter-banner.png' : ''))
const broken = ref('')
const dateLabel = computed(() =>
  [props.page.startsAt, props.page.endsAt]
    .map((t) => (t ? formatBenefitDate(t).split(' ')[0]?.replaceAll('/', '.') : ''))
    .filter(Boolean)
    .join(' — '),
)
const countdown = computed(() => formatCountdown(props.page.endsAt, now.value))
</script>
<template>
  <article
    class="topic mx-auto w-full max-w-[1080px] min-w-0 break-words"
    :style="{
      '--accent-page': page.color,
      '--gap-page': page.gap + 'px',
      '--round-page': page.radius + 'px',
    }"
  >
    <header
      class="relative isolate overflow-hidden px-6 py-12 text-white sm:px-10"
      :class="{ banner: featured }"
      :style="{ backgroundColor: page.color }"
    >
      <img
        v-if="cover && broken !== cover"
        :src="cover"
        :style="{ objectPosition: page.focus || 'center' }"
        referrerpolicy="no-referrer"
        alt=""
        class="absolute inset-0 -z-20 size-full object-cover"
        @error="broken = cover"
      >
      <div class="absolute inset-0 -z-10 bg-gradient-to-r from-black/60 to-black/15" />
      <div v-if="!featured" class="orbit" aria-hidden="true" />
      <div class="text-xs font-medium tracking-[.22em] uppercase">
        <div v-if="featured" class="flex flex-wrap items-center gap-2 tracking-normal">
          <Snowflake v-if="page.banner === 'winter' && !page.cover" class="size-4" />
          {{ fill(page.badge || '活动专题') }}
          <span v-if="dateLabel" class="border-l border-white/40 pl-3">{{ dateLabel }}</span>
        </div>
        <template v-else>
          OmniGate / 活动专题
        </template>
      </div>
      <h1 class="mt-8 text-3xl font-semibold tracking-tight sm:text-4xl">
        {{ fill(page.title) }}
      </h1>
      <p class="mt-3 max-w-xl whitespace-pre-line text-sm leading-7">
        {{ fill(page.summary) }}
      </p>
      <div v-if="featured && page.countdown" class="mt-7 flex items-center gap-2 text-sm tabular-nums">
        <Clock3 class="size-4" /><span v-if="page.endsAt">距活动结束</span><b>{{ countdown }}</b>
      </div>
    </header>
    <template v-for="(b, i) in page.blocks" :key="i">
      <section v-if="featured && i === groups[0]?.i && active" class="grid min-w-0 gap-4">
        <Tabs
          v-if="groups.length > 1"
          :model-value="String(active.i)"
          class="overflow-x-auto"
          @update:model-value="tab = String($event)"
        >
          <TabsList class="switcher">
            <TabsTrigger v-for="group in groups" :key="group.i" :value="String(group.i)">
              <component :is="icons[group.b.icon || 'gift']" />{{
                fill(group.b.title, group.b) || '活动 ' + (group.i + 1)
              }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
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
          :invited="referral?.paidInvitees"
          :member="member"
          :now="now"
          :preview="preview"
        />
        <p v-else class="panel">
          请选择关联活动
        </p>
      </section>
      <section v-else-if="featured && b.kind === 'stats' && allowed(b)" class="panel summary">
        <h2 class="flex items-center gap-2 font-semibold">
          <Wallet class="size-5" />{{ fill(b.title, b) }}
        </h2>
        <span v-for="(row, j) in cells(b.text)" :key="j" class="text-muted-foreground text-sm">{{ fill(row[0] ?? '', b) }}
          <b class="text-foreground ml-1 tabular-nums">{{ fill(row[1] ?? '', b) }}</b></span>
        <Button
          v-if="member && counts && ids.length"
          variant="ghost"
          size="sm"
          class="ml-auto"
          @click="showRewards = true"
        >
          奖励明细<ArrowUpRight />
        </Button>
      </section>
      <section
        v-else-if="allowed(b) && !(featured && b.kind === 'campaigns')"
        :style="{ '--cols': b.columns }"
      >
        <h2 v-if="b.title && b.kind !== 'button'" class="mb-3 flex items-center gap-2 text-lg font-semibold">
          <span class="h-4 w-1 rounded-full" :style="{ backgroundColor: page.color }" />{{ fill(b.title, b) }}
        </h2>
        <div v-if="b.kind === 'text'" class="panel space-y-2 text-sm leading-7">
          <div
            v-for="(line, j) in b.text.split('\n')"
            :key="j"
            :class="{ 'text-lg font-semibold': line.startsWith('## ') }"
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
          class="panel flex items-center gap-3 text-xl font-medium tabular-nums"
        >
          <Clock3 class="size-5" />{{ countdown }}
        </div>
        <div v-else-if="b.kind === 'stats'" class="tiles">
          <div v-for="(row, j) in cells(b.text)" :key="j" class="panel">
            <div class="text-muted-foreground text-sm">
              {{ fill(row[0] ?? '', b) }}
            </div>
            <div class="mt-2 text-2xl font-semibold tabular-nums">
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
              <div class="text-sm font-medium">
                {{ campaignRewardTitle(c) }}
              </div>
              <p class="text-muted-foreground flex-1 whitespace-pre-line text-sm leading-6">
                {{ c.description }}
              </p>
              <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
                <span>{{ c.stock >= 0 ? '剩余 ' + c.stock + ' 份' : '不限量' }} ·
                  {{ c.automatic ? '自动发放' : '自行领取' }}</span>
                <Button as-child size="sm" variant="outline">
                  <RouterLink :to="'/benefits/' + c.id">
                    {{ claimed(c.id) || c.automatic || !c.stock ? '查看详情' : '查看并领取' }}<ArrowUpRight />
                  </RouterLink>
                </Button>
              </div>
            </div>
          </div>
          <p v-if="!list(b).length" class="text-muted-foreground text-sm">
            {{ preview ? '请选择关联活动' : '活动暂未开放' }}
          </p>
        </div>
        <div v-else-if="b.kind === 'progress'" class="panel">
          <div class="mb-4 text-sm">
            {{ b.target === 'invite' ? '有效直邀' : '累计兑换' }}
            {{ Number.isFinite(achieved(b)) ? achieved(b) : '—' }} {{ b.target === 'invite' ? '人' : '元' }}
          </div>
          <ol class="flex overflow-x-auto">
            <li
              v-for="n in levels(b.text)"
              :key="n"
              class="flex-1 border-t-4 px-3 pt-2 text-center text-sm tabular-nums whitespace-nowrap"
              :style="Number(achieved(b)) >= n ? { borderColor: page.color } : {}"
            >
              <span class="inline-flex items-center gap-1"><Check
                v-if="Number(achieved(b)) >= n"
                class="bg-action size-4 rounded-full p-0.5 text-white"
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
        <div v-else-if="b.kind === 'faq'" class="panel divide-y">
          <details v-for="(row, j) in cells(b.text)" :key="j" class="py-3">
            <summary class="flex cursor-pointer items-center justify-between text-sm font-medium">
              {{ fill(row[0] ?? '', b) }}<ChevronDown class="size-4" />
            </summary>
            <p class="text-muted-foreground mt-2 text-sm leading-6">
              {{ fill(row.slice(1).join('|'), b) }}
            </p>
          </details>
        </div>
        <Button v-else-if="b.kind === 'button' && Object.hasOwn(targets, b.target)" as-child>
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
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--gap-page);
  container-type: inline-size;
}
.panel,
header {
  border-radius: var(--round-page);
}
.panel {
  background: var(--card);
  border: 1px solid var(--border);
  padding: 1.15rem;
  min-width: 0;
}
.tiles {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
}
.orbit {
  position: absolute;
  z-index: -1;
  width: 55%;
  aspect-ratio: 1;
  right: -8%;
  top: -35%;
  border-radius: 100%;
  border: 1px solid #ffffff40;
  box-shadow:
    0 0 0 36px #ffffff0b,
    0 0 0 72px #ffffff0b,
    0 0 0 108px #ffffff0b;
}
@container (max-width:640px) {
  .tiles {
    grid-template-columns: minmax(0, 1fr);
  }
}
.banner {
  padding: 38px 44px;
  min-height: 250px;
  display: flex;
  flex-direction: column;
  justify-content: center;
}
.banner h1 {
  font-size: 46px;
  margin-top: 22px;
  line-height: 1.15;
}
.banner p {
  font-size: 16px;
  margin-top: 8px;
}
.switcher {
  display: flex;
  width: 100%;
  min-width: max-content;
  height: auto;
  padding: 4px;
}
.switcher :deep(button) {
  flex: 1 0 auto;
  min-height: 40px;
}
.summary {
  display: flex;
  gap: 14px 26px;
  align-items: center;
  flex-wrap: wrap;
  padding: 24px;
}
.summary span {
  border-left: 1px solid var(--border);
  padding-left: 22px;
}
@container (max-width:640px) {
  .banner {
    padding: 22px;
    min-height: 218px;
  }
  .banner h1 {
    font-size: 31px;
  }
  .banner p {
    font-size: 14px;
  }
  .switcher :deep(button) {
    flex-direction: column;
    font-size: 12px;
    padding: 5px 7px;
    gap: 4px;
  }
  .summary {
    padding: 16px;
    gap: 12px;
  }
  .summary h2 {
    width: 100%;
  }
  .summary span {
    padding: 0;
    border: 0;
    font-size: 12px;
  }
}
</style>

<script setup lang="ts">
import type { Block, Progress, Topic } from '@/lib/benefitPages'
import type { PublicCampaign } from '@/lib/benefits'
import type { PurchaseOption, ReferralInfo, ReferralRebate } from '@/lib/types'
import { computed, ref, onBeforeUnmount } from 'vue'
import { cells, interpolate, levels, linked, targets } from '@/lib/benefitPages'
import { campaignState, formatBenefitDate, campaignRewardTitle } from '@/lib/benefits'
import { ArrowUpRight, ChevronDown, Clock3 } from '@lucide/vue'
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
  const threshold = levels(
    props.page.blocks.find((b) => b.kind === 'progress' && b.target !== 'invite')?.text ?? '',
  ).find((n) => n > Number(props.progress?.recharge))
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
const countdown = computed(() => {
  if (!props.page.endsAt) return '长期有效'
  const seconds = Math.max(0, Math.floor((Date.parse(props.page.endsAt) - now.value) / 1000))
  return seconds
    ? Math.floor(seconds / 86400) +
        ' 天 ' +
        [seconds / 3600, (seconds % 3600) / 60, seconds % 60]
          .map((v) => String(Math.floor(v)).padStart(2, '0'))
          .join(' : ')
    : '已结束'
})
</script>
<template>
  <article
    class="topic mx-auto w-full max-w-5xl min-w-0 break-words"
    :style="{
      '--accent-page': page.color,
      '--gap-page': page.gap + 'px',
      '--round-page': page.radius + 'px',
    }"
  >
    <header
      class="relative isolate overflow-hidden px-6 py-12 text-white sm:px-10"
      :style="{ backgroundColor: page.color }"
    >
      <img
        v-if="page.cover"
        :src="page.cover"
        referrerpolicy="no-referrer"
        alt=""
        class="absolute inset-0 -z-20 size-full object-cover"
      >
      <div class="absolute inset-0 -z-10 bg-gradient-to-r from-black/60 to-black/15" />
      <div class="orbit" aria-hidden="true" />
      <div class="text-xs font-medium tracking-[.22em] uppercase">
        OmniGate / 活动专题
      </div>
      <h1 class="mt-8 text-3xl font-semibold tracking-tight sm:text-4xl">
        {{ fill(page.title) }}
      </h1>
      <p class="mt-3 max-w-xl whitespace-pre-line text-sm leading-7">
        {{ fill(page.summary) }}
      </p>
    </header>
    <template v-for="(b, i) in page.blocks" :key="i">
      <section v-if="allowed(b)" :style="{ '--cols': b.columns }">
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
              {{ Number(achieved(b)) >= n ? '✓ ' : '' }}{{ n }}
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
</style>

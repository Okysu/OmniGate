<script setup lang="ts">
import TopicClaim from './TopicClaim.vue'
import { computed, ref } from 'vue'
import { ArrowRight, Check, ChevronRight } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { campaignTiers, tierFills, tierProgress } from '@/lib/benefitPages'
import { rewardParts as parts, campaignRewards, campaignRewardTitle, campaignState, type PublicCampaign } from '@/lib/benefits'
const props = defineProps<{
  title: string
  items: PublicCampaign[]
  start: string | null
  display?: string
  recharge?: string
  invited?: number
  counts?: Record<string, number>
  available?: Record<string, number>
  member: boolean
  now: number
  preview?: boolean
}>()
const tiers = computed(() => (props.display === 'choices' ? [] : campaignTiers(props.items, props.items[0]?.startsAt ?? props.start)))
const invite = computed(() => tiers.value[0]?.invite)
const amount = computed(() => Number(invite.value ? props.invited : props.recharge))
const progress = computed(() =>
  tierProgress(
    tiers.value.map((t) => t.threshold),
    amount.value,
  ),
)
const next = computed(() => tiers.value[progress.value.next])
const fills = computed(() => tierFills(tiers.value.map((t) => t.threshold), amount.value))
// Keep the selected content mounted throughout the dialog exit transition.
const dialogOpen = ref(false)
const selected = ref<string>()
const detail = computed(() => props.items.find(c => c.id === selected.value))
function show(c?: PublicCampaign) {
  selected.value = c?.id
  dialogOpen.value = true
}
const claimed = (c: PublicCampaign) => (props.counts?.[c.id] ?? 0) >= c.perUserLimit
function state(c: PublicCampaign) {
  if (claimed(c)) return campaignRewards(c).some(r => r.type === 'discount') ? '已享折扣' : '已到账'
  const status = campaignState(c, props.now)
  if (status !== '进行中') return status
  return props.available?.[c.id] ? '已达标' : status
}
const history = computed(() => !!props.items[0]?.includeHistory)
function unit(n: number) {
  return invite.value ? n + ' 人' : '¥' + Number(n.toFixed(6))
}
const ready = computed(() =>
  props.items.find(
    (c) => !claimed(c) && props.available?.[c.id] && !c.automatic && campaignState(c, props.now) === '进行中',
  ),
)
const route = computed(() => !props.member ? '/login' : invite.value ? '/console/referral' : '/console/billing')
</script>
<template>
  <div class="rewards">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div class="min-w-0">
        <h2 class="text-2xl font-semibold tracking-tight">
          {{ title }}
        </h2>
        <p v-if="tiers.length" class="text-muted-foreground mt-2 text-[15px]">
          <template v-if="Number.isFinite(amount)">
            {{ invite ? '有效直邀' : history ? '开站以来累计充值' : '活动期累计充值' }} <b class="text-foreground">{{ unit(amount) }}</b><template v-if="next">
              ，再{{ invite ? '邀' : '充' }} <b class="tone">{{ unit(next.threshold - amount) }}</b> 可得 <b class="text-foreground">{{ parts(next.c).big }}</b>
            </template><template v-else>
              ，已达到最高档
            </template>
          </template>
          <template v-else>
            {{ member ? '个人进度暂不可用' : '登录后查看个人进度' }}
          </template>
        </p>
      </div>
      <Button v-if="ready && member && !preview" size="lg" class="fill" @click="show(ready)">
        查看并领取<ArrowRight />
      </Button>
      <Button v-else-if="tiers.length" as-child size="lg" class="fill">
        <RouterLink :to="route">
          {{ !member ? '登录参与' : invite ? '邀请好友' : '去充值' }}<ArrowRight />
        </RouterLink>
      </Button>
    </div>
    <ol v-if="tiers.length" class="ladder" :class="{ steps: tiers.length < 7 }" :style="{ '--count': tiers.length }">
      <li
        v-for="({ c, threshold }, i) in tiers"
        :key="c.id"
        :class="{ done: claimed(c), reached: amount >= threshold, next: !claimed(c) && (i === progress.next || amount >= threshold) }"
        :style="{ '--i': i, '--fill': fills[i] + '%' }"
      >
        <button type="button" class="tier" @click="show(c)">
          <span class="need">{{ invite ? '邀请' : '满' }} {{ unit(threshold) }}</span>
          <span class="gain" :title="campaignRewardTitle(c)">
            <b :class="{ long: parts(c).big.length > 7 }">{{ parts(c).big }}</b>
            <small>{{ parts(c).small }}</small>
          </span>
          <span class="state">{{
            state(c) !== '进行中'
              ? state(c)
              : amount >= threshold
                ? '已达门槛'
                : i === progress.next
                  ? '还差 ' + unit(threshold - amount)
                  : c.stock < 0 ? '不限量' : '剩 ' + c.stock + ' 份'
          }}</span>
        </button>
        <span class="rail" aria-hidden="true"><i /></span>
        <span class="point" aria-hidden="true"><Check v-if="claimed(c)" class="size-3.5" :stroke-width="3" /></span>
      </li>
    </ol>
    <div v-else class="tickets">
      <article v-for="c in items" :key="c.id" class="ticket" :class="{ off: state(c) === '已领完' || state(c) === '已结束' }">
        <div class="face">
          <span class="flex items-start justify-between gap-3 text-sm"><span class="font-medium">{{ c.title }}</span><span class="tag">{{ state(c) }}</span></span>
          <b :class="{ long: parts(c).big.length > 7 }">{{ parts(c).big }}</b>
          <small>{{ parts(c).small }}</small>
        </div>
        <div class="stub">
          <button type="button" class="text-muted-foreground hover:text-foreground flex min-h-9 items-center text-sm" @click="show(c)">
            {{ c.stock < 0 ? '不限量' : '剩 ' + c.stock + ' 份' }}<ChevronRight class="size-4" /><span class="sr-only">查看{{ c.title }}详情</span>
          </button>
          <TopicClaim :campaign="c" :now="now" />
        </div>
      </article>
    </div>
    <button type="button" class="text-muted-foreground hover:text-foreground flex items-center justify-self-start text-sm" @click="show()">
      查看完整规则<ChevronRight class="size-4" />
    </button>
  </div>
  <Dialog v-model:open="dialogOpen">
    <DialogContent class="max-h-[85dvh] overflow-y-auto">
      <DialogTitle>{{ detail?.title ?? title }}</DialogTitle>
      <DialogDescription>{{ detail ? '奖励详情' : '活动规则' }}</DialogDescription>
      <section v-for="c in detail ? [detail] : items" :key="c.id" class="space-y-2 border-t pt-3 text-sm">
        <h4 v-if="!detail" class="font-semibold">
          {{ c.title }}
        </h4>
        <p>{{ campaignRewardTitle(c) }} · {{ c.stock < 0 ? '不限量' : '剩余 ' + c.stock + ' 份' }}</p>
        <p class="text-muted-foreground whitespace-pre-line">
          {{ c.description }}
        </p>
        <p v-for="(line, j) in c.requirements" :key="j">
          {{ line }}
        </p>
        <TopicClaim :campaign="c" :now="now" />
      </section>
    </DialogContent>
  </Dialog>
</template>
<style scoped>
.rewards {
  display: grid;
  gap: 26px;
}
.tone {
  color: var(--tone);
}
.fill {
  background: var(--tone-fill);
  color: #fff;
}
b.long {
  font-size: 18px;
  line-height: 1.4;
  letter-spacing: 0;
}
small {
  font-size: 13px;
  line-height: 1.5;
}

/* A list with the way marked on the left; from tablet width a rising staircase. */
.ladder {
  display: grid;
}
.ladder li {
  position: relative;
  padding: 0 0 12px 34px;
}
.tier {
  display: grid;
  width: 100%;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 2px 12px;
  border-radius: 14px;
  background: var(--muted);
  padding: 14px 16px;
  text-align: left;
  transition: background-color 0.15s;
}
.tier:hover {
  background: color-mix(in oklab, var(--tone) 12%, var(--card));
}
.need {
  font-size: 14px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.gain {
  display: grid;
  grid-row: 2;
  min-width: 0;
  overflow-wrap: anywhere;
}
.gain b {
  font-size: 30px;
  font-weight: 700;
  line-height: 1.25;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}
.gain small,
.state {
  color: var(--muted-foreground);
}
.state {
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.next .tier {
  background: color-mix(in oklab, var(--tone) 9%, var(--card));
  box-shadow: inset 0 0 0 2px var(--tone);
}
.next .state {
  color: var(--tone);
  font-weight: 600;
}
.done .tier {
  background: var(--tone-fill);
  color: #fff;
}
.done .tier small,
.done .state {
  color: rgb(255 255 255 / 85%);
}
.point {
  position: absolute;
  top: calc(50% - 16px);
  left: 0;
  display: grid;
  width: 20px;
  height: 20px;
  z-index: 1;
  place-items: center;
  border: 2px solid var(--track);
  border-radius: 50%;
  background: var(--card);
}
.next .point {
  border-color: var(--tone);
}
.reached .point,
.done .point {
  border-color: var(--tone-fill);
  background: var(--tone-fill);
  color: #fff;
}
.rail {
  position: absolute;
  top: calc(-50% - 10px);
  left: 8px;
  width: 4px;
  height: 100%;
  background: var(--track);
}
li:first-child .rail {
  top: 0;
  height: 50%;
  border-radius: 4px 4px 0 0;
}
.rail i {
  display: block;
  width: 100%;
  height: var(--fill);
  background: var(--tone);
}
@container (min-width: 720px) {
  .steps {
    margin-inline: -6px;
    grid-template-columns: repeat(var(--count), minmax(0, 1fr));
    align-items: end;
  }
  .steps li {
    padding: 0 6px 38px;
  }
  .steps .tier {
    min-height: calc(172px + var(--i) * 22px);
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto 1fr auto;
    padding: 18px;
  }
  .steps .gain {
    align-content: center;
  }
  .steps .gain b:not(.long) {
    font-size: 38px;
  }
  .steps .point {
    top: auto;
    bottom: 0;
    left: calc(50% - 10px);
  }
  .steps .rail,
  .steps li:first-child .rail {
    top: auto;
    bottom: 8px;
    left: -50%;
    width: 100%;
    height: 4px;
  }
  .steps li:first-child .rail {
    left: 6px;
    width: calc(50% - 6px);
    border-radius: 4px 0 0 4px;
  }
  .steps .rail i {
    width: var(--fill);
    height: 100%;
  }
}

.tickets {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(212px, 100%), 1fr));
  gap: 16px;
}
.ticket {
  --notch: 9px;
  display: flex;
  min-width: 0;
  flex-direction: column;
  border-radius: 16px;
  background: color-mix(in oklab, var(--tone) 9%, var(--card));
  mask:
    radial-gradient(circle var(--notch) at 0 calc(100% - 64px), transparent 97%, #000) left / 51% 100% no-repeat,
    radial-gradient(circle var(--notch) at 100% calc(100% - 64px), transparent 97%, #000) right / 51% 100% no-repeat;
}
.face {
  display: grid;
  flex: 1;
  align-content: start;
  gap: 4px;
  padding: 20px 22px 18px;
  overflow-wrap: anywhere;
}
.face > b {
  margin-top: 14px;
  color: var(--tone);
  font-size: 42px;
  font-weight: 700;
  line-height: 1.15;
  letter-spacing: -0.03em;
}
.face > b.long {
  font-size: 20px;
  line-height: 1.4;
  letter-spacing: 0;
}
.face small {
  color: var(--muted-foreground);
}
.tag {
  flex: none;
  color: var(--muted-foreground);
  font-size: 13px;
}
.stub {
  display: flex;
  height: 64px;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-inline: 16px;
  border-top: 2px dashed color-mix(in oklab, var(--tone) 30%, transparent);
  padding-inline: 6px;
}
.stub :deep([data-slot='button']:not(:disabled)) {
  background: var(--tone-fill);
  color: #fff;
}
.off .face {
  opacity: 0.6;
}
</style>

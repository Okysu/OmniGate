<script setup lang="ts">
import TopicClaim from './TopicClaim.vue'
import { computed, ref } from 'vue'
import { ArrowRight, Check, LockKeyhole, Ticket, Gift, Layers, Gem, Info, ChevronRight } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { campaignTiers, tierProgress } from '@/lib/benefitPages'
import { quotaPack, campaignRewards, campaignRewardTitle, campaignState, type PublicCampaign } from '@/lib/benefits'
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
const icons = [Ticket, Gift, Layers, Gem]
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
function pack(c: PublicCampaign) {
  const rewards = campaignRewards(c)
  return rewards.length === 1 && rewards[0] ? quotaPack(rewards[0]) : undefined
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
  <div class="reward-panel">
    <div class="intro">
      <h3 class="text-xl font-semibold">
        {{ title }}
        <span class="bg-muted ml-1 inline-block rounded-md px-2 py-1 align-middle text-xs font-normal">{{ items.length }} 档奖励</span>
      </h3>
      <p v-if="tiers.length" class="mt-2 text-sm">
        <template v-if="Number.isFinite(amount)">
          {{ invite ? '有效直邀' : history ? '开站以来累计充值' : '活动期累计充值' }} <b>{{ unit(amount) }}</b><template v-if="next">
            ，还差 <b>{{ unit(next.threshold - amount) }}</b> 达到下一档
          </template><template v-else>
            ，已达到最高档
          </template>
        </template>
        <template v-else>
          {{ member ? '个人进度暂不可用' : '登录后查看个人进度' }}
        </template>
      </p>
    </div>
    <Button v-if="ready && member && !preview" class="cta" @click="show(ready)">
      查看并领取<ArrowRight />
    </Button>
    <Button v-else-if="tiers.length" as-child class="cta">
      <RouterLink :to="route">
        {{ !member ? '登录参与' : invite ? '邀请好友' : '去兑换' }}<ArrowRight />
      </RouterLink>
    </Button>
    <div v-if="tiers.length" class="track">
      <div class="steps" :style="{ '--count': tiers.length }">
        <div v-if="tiers.length > 1" class="rail">
          <div :style="{ width: progress.percent + '%' }" />
        </div>
        <button
          v-for="({ c, threshold }, i) in tiers"
          :key="c.id"
          class="step"
          :class="{ done: claimed(c), active: !claimed(c) && (i === progress.next || amount >= threshold) }"
          @click="show(c)"
        >
          <span class="glyph"><component :is="icons[i % icons.length]" class="size-5" /></span>
          <strong v-if="pack(c)" class="pack">
            <span>{{ pack(c)?.label }}</span>
            <b>${{ pack(c)?.amount }}</b>
            <span>{{ pack(c)?.duration }}有效</span>
          </strong>
          <strong v-else class="text-sm" :title="campaignRewardTitle(c)">{{ campaignRewardTitle(c) }}</strong>
          <span class="point"><Check v-if="claimed(c)" class="size-4" :stroke-width="3" /><span
            v-else-if="i === progress.next || amount >= threshold"
            class="size-2 rounded-full bg-current"
          /><LockKeyhole v-else class="size-3" /></span>
          <b>{{ invite ? '邀' : '满' }} {{ unit(threshold) }}</b>
          <small>{{
            state(c) !== '进行中'
              ? state(c)
              : amount >= threshold
                ? '已达门槛'
                : i === progress.next
                  ? '还差 ' + unit(threshold - amount)
                  : Number.isFinite(amount)
                    ? '待解锁'
                    : '查看详情'
          }}</small>
        </button>
      </div>
    </div>
    <div v-else class="options">
      <button
        v-for="c in items"
        :key="c.id"
        class="hover:bg-muted grid min-w-0 gap-2 rounded-xl border p-4 text-left"
        @click="show(c)"
      >
        <span class="text-sm">{{ c.title }}</span><b class="text-lg">{{ campaignRewardTitle(c) }}</b>
        <span class="text-muted-foreground text-xs">{{ state(c) }} · {{ c.stock < 0 ? '不限量' : '剩余 ' + c.stock + ' 份' }}</span>
      </button>
    </div>
    <div class="bottom">
      <span class="flex items-center gap-1"><Info class="size-4 shrink-0" />点击档位查看奖励及剩余份数</span><button class="flex shrink-0 items-center" @click="show()">
        查看规则<ChevronRight class="size-4" />
      </button>
    </div>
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
.reward-panel {
  display: grid;
  grid-template-columns: 1fr auto;
  align-items: center;
  gap: 22px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--round-page);
  padding: 32px 32px 18px;
}
.track,
.options,
.bottom {
  grid-column: 1/-1;
}
.track {
  overflow-x: auto;
  padding: 6px 0;
}
.steps {
  position: relative;
  display: grid;
  grid-template-columns: repeat(var(--count), 1fr);
  min-width: calc(var(--count) * 76px);
}
.rail {
  position: absolute;
  inset-inline: calc(50% / var(--count));
  top: 127px;
  height: 2px;
  background: var(--border);
}
.rail div {
  height: 100%;
  background: var(--action);
}
.step {
  position: relative;
  display: flex;
  min-width: 0;
  flex-direction: column;
  align-items: center;
  cursor: pointer;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
}
.step:focus-visible {
  outline-offset: -2px;
}
.glyph,
.point {
  display: grid;
  place-items: center;
  background: var(--muted);
  color: var(--muted-foreground);
}
.glyph {
  width: 40px;
  height: 40px;
  border-radius: 12px;
}
.step strong {
  height: 76px;
  display: grid;
  align-content: center;
  line-height: 18px;
  max-width: 95%;
  overflow-wrap: anywhere;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pack span {font-size: 12px;font-weight:400}
.pack b {font-size:20px;line-height:26px}
.point {
  border-radius: 50%;
  width: 24px;
  height: 24px;
  box-shadow: 0 0 0 5px var(--card);
  margin-bottom: 12px;
}
.done .point {
  background: var(--action);
  color: var(--card);
}
.active .point {
  border: 2px solid var(--action);
  background: var(--card);
}
.active .point,
.active strong,
.active small,
.step:hover strong {
  color: var(--action);
}
.active .glyph,
.done .glyph {
  color: var(--action);
  background: color-mix(in srgb, var(--action) 9%, var(--card));
}
small,
.bottom {
  color: var(--muted-foreground);
  font-size: 12px;
}
.done small {
  color: var(--action);
}
.bottom {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  border-top: 1px solid var(--border);
  padding-top: 16px;
}
.options {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(165px, 100%), 1fr));
  gap: 12px;
}
@container (max-width:640px) {
  .reward-panel {
    grid-template-columns: minmax(0, 1fr);
    padding: 18px 14px;
    gap: 16px;
  }
  .cta {
    grid-row: 3;
  }
  .options {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .step {
    font-size: 12px;
  }
  .step strong {
    font-size: 12px;
  }
  .steps {
    min-width: calc(var(--count) * 82px);
  }
}
</style>

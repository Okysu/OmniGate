<script setup lang="ts">
import type { ActivityTrigger, Campaign } from '@/lib/benefits'
import type { Plan } from '@/lib/types'
import { computed } from 'vue'
import { emptyReward, benefitDateInput, triggerNames } from '@/lib/benefits'
import MultiSelect from '@/components/MultiSelect.vue'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'

defineProps<{ plans: Plan[] }>()
const form = defineModel<Campaign>({ required: true })
const trigger = computed(() => form.value.trigger)
const once = ['newDiscount', 'firstRecharge', 'firstPurchase', 'paidActive', 'active', 'continuous']
function change(value: unknown) {
  if (form.value.trigger?.kind === 'newDiscount' && value !== 'newDiscount') form.value.rewards = [emptyReward()]
  if (value === 'newDiscount') {
    form.value.rewards = [{ type: 'discount' }]
    if (form.value.stock < 0) form.value.stock = 7
  }
  if (value === 'none') {
    delete form.value.trigger
    return
  }
  const kind = value as ActivityTrigger['kind']
  form.value.trigger = { kind, auto: false, ...(kind.toLowerCase().includes('recharge') ? { amount: '10' } : { count: kind === 'continuous' ? 30 : 1 }) }
  form.value.price = '0'
  form.value.perUserLimit = 1
  form.value.startsAt ||= benefitDateInput(new Date().toISOString())
}
</script>

<template>
  <fieldset class="space-y-4 rounded-lg border p-4">
    <legend class="px-2 text-sm font-medium">
      触发条件
    </legend>
    <Select :model-value="trigger?.kind ?? 'none'" @update:model-value="change">
      <SelectTrigger class="w-full" aria-label="触发方式">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="none">
          普通福利 · 仅校验领取条件
        </SelectItem>
        <SelectItem v-for="(label, kind) in triggerNames" :key="kind" :value="kind">
          {{ label }}
        </SelectItem>
      </SelectContent>
    </Select>
    <template v-if="trigger">
      <div v-if="trigger.amount !== undefined" class="space-y-2">
        <div v-if="trigger.kind === 'totalRecharge'" class="flex items-center justify-between gap-3">
          <Label for="include-history">从开站累计充值</Label>
          <Switch id="include-history" v-model="trigger.includeHistory" />
        </div>
        <p v-if="trigger.includeHistory" class="text-muted-foreground text-xs">
          计入当前工作区历史充值，直至活动结束。开始时间只限制领取和自动发放。
        </p>
        <Label for="recharge">充值门槛</Label>
        <Input id="recharge" v-model="trigger.amount" required inputmode="decimal" />
        <p class="text-muted-foreground text-xs">
          计入余额兑换码到账，以及调整余额时勾选「真实充值」的加款。累计充值每满一档可领一次，单笔充值每笔最多计一次。
        </p>
      </div>
      <template v-else>
        <Label for="trigger-plans">适用套餐</Label>
        <MultiSelect id="trigger-plans" :model-value="trigger.planIds ?? []" :options="plans.map(p => ({ label: p.name, value: p.id }))" :empty-label="trigger.kind === 'newDiscount' ? '请选择指定套餐' : '全部套餐'" placeholder="搜索套餐" @update:model-value="trigger.planIds = $event" />
        <template v-if="!once.includes(trigger.kind) || trigger.kind === 'continuous'">
          <Label for="threshold">{{ trigger.kind === 'continuous' ? '同一有效订阅已持续的天数' : '每满多少笔发一组（加油包可指定套餐）' }}</Label>
          <Input id="threshold" :model-value="trigger.count" type="number" min="1" max="3650" required @update:model-value="trigger.count = Number($event)" />
        </template>
        <p v-if="trigger.kind === 'active'" class="text-muted-foreground text-xs">
          订阅须在活动开始前或开始时生效，且领取时仍有效。
        </p>
      </template>
      <p v-if="trigger.kind === 'newDiscount'" class="text-muted-foreground text-xs">
        新购指定套餐结算时立减 5%，最多减 4.95。每人一次，须指定套餐、有限库存及结束时间，不含续费和升级。
      </p>
      <template v-else>
        <p class="text-muted-foreground text-xs">
          默认按活动起止时间统计，开始时间可设为过去以补发。首次按关联工作区全部历史判断。持有条件按当前订阅计算。
        </p>
        <div class="space-y-2">
          <Label for="exclusive">互斥组（可选）</Label>
          <Input id="exclusive" :model-value="trigger.exclusive ?? ''" maxlength="50" placeholder="同名组仅可领一次，留空可叠加" @update:model-value="trigger.exclusive = String($event); if (trigger.exclusive) form.perUserLimit = 1" />
        </div>
        <div class="flex items-center justify-between gap-3">
          <Label for="auto">达标自动发放</Label>
          <Switch id="auto" v-model="trigger.auto" />
        </div>
        <p v-if="trigger.auto" class="text-muted-foreground text-xs">
          发布后每分钟检查，每批最多 50 人，每人一组。建议先保存草稿预览名单，并设置库存控制预算。互斥活动先到账者优先。
        </p>
      </template>
    </template>
  </fieldset>
</template>

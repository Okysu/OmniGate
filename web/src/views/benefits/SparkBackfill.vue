<script setup lang="ts">
import type { Campaign, SparkPreview, SparkResult } from '@/lib/benefits'
import type { Plan } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { errorMessage } from '@/lib/api'
import { benefitsApi, campaignRewards, rewardTitle } from '@/lib/benefits'

const props = defineProps<{ tier: Campaign, plans: Plan[] }>()
const emit = defineEmits<{ back: [], saved: [] }>()
const preview = ref<SparkPreview>()
const busy = ref(false)
const error = ref('')
const confirmed = ref(false)
const result = ref<SparkResult>()
const rewards = computed(() => {
  const planName = (id: string) => props.plans.find(p => p.id === id)?.name ?? id
  return campaignRewards(props.tier).map((r) => {
    if (r.type === 'subscription' && r.planId) return planName(r.planId)
    if (r.type === 'reset_card') return [rewardTitle(r), r.validDays ? r.validDays + ' 天' : '长期有效', r.planIds?.map(planName).join('、') || '不限套餐'].join(' · ')
    return rewardTitle(r)
  })
})
const recipients = computed(() => {
  const p = preview.value
  return p ? p.items.slice(0, p.stock < 0 ? p.items.length : p.stock) : []
})
async function load() {
  busy.value = true
  confirmed.value = false
  error.value = ''
  preview.value = undefined
  result.value = undefined
  try {
    const p = await benefitsApi.sparkPreview(props.tier.id)
    if (p.version !== props.tier.version) {
      error.value = '活动或库存已变更，请返回列表重新打开。'
      return
    }
    preview.value = p
  }
  catch (err) { error.value = errorMessage(err) }
  finally { busy.value = false }
}
onMounted(load)
async function send() {
  if (!confirmed.value || busy.value || !preview.value?.available || !recipients.value.length) return
  busy.value = true
  error.value = ''
  try {
    result.value = await benefitsApi.sparkBackfill(props.tier.id, preview.value.version, recipients.value.map(u => u.id))
    emit('saved')
  }
  catch (err) { error.value = errorMessage(err) + '，请返回列表并重新核对待发名单。' }
  finally { busy.value = false; confirmed.value = false }
}
</script>

<template>
  <section class="space-y-4 text-sm">
    <div class="bg-muted space-y-1 rounded-lg p-3">
      <p class="font-medium">
        {{ tier.trigger ? tier.title : `有效直邀满 ${tier.conditions.minPaidInvitees} 人` }}，每人本批获得一组
      </p>
      <p v-for="(reward, index) in rewards" :key="index">
        {{ reward }}
      </p>
    </div>
    <p v-if="error" role="alert" class="text-destructive">
      {{ error }}
    </p>
    <p v-if="busy" role="status">
      正在处理…
    </p>
    <template v-if="preview">
      <p v-if="result" role="status">
        成功 {{ result.granted.length }} 人，未发放 {{ Object.keys(result.failed).length }} 人。返回列表再次预览可查看剩余名单。
      </p>
      <p v-else>
        已排除没有待领奖励的用户。待发 {{ preview.total }} 人，本批 {{ recipients.length }} 人（每批最多 50 人，受活动及套餐库存限制）。
      </p>
      <div v-if="recipients.length" class="max-h-64 overflow-auto rounded-md border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>用户</TableHead>
              <TableHead>{{ tier.trigger ? '可领组数' : '有效直邀' }}</TableHead>
              <TableHead v-if="result">
                结果
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="user in recipients" :key="user.id">
              <TableCell>
                {{ user.name }}<p class="text-muted-foreground font-mono text-xs">
                  {{ user.id }}
                </p>
              </TableCell>
              <TableCell>{{ tier.trigger ? user.pending : user.paidInvitees + ' 人' }}</TableCell>
              <TableCell v-if="result">
                {{ result.failed[user.id] ?? '已发放' }}
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
      <p v-if="!preview.available">
        当前档位未发布、不在活动期内或库存不足，仅可预览。
      </p>
      <label v-else-if="!result && recipients.length && !error" class="flex items-center gap-2">
        <Checkbox :model-value="confirmed" :disabled="busy" @update:model-value="v => confirmed = v === true" />
        已核对本批名单和奖励，确认直接发放
      </label>
    </template>
    <div class="flex gap-2">
      <Button variant="outline" :disabled="busy" @click="emit('back')">
        返回列表
      </Button>
      <Button v-if="preview?.available && recipients.length && !result && !error" :disabled="busy || !confirmed" @click="send">
        补发给 {{ recipients.length }} 人
      </Button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, inject } from 'vue'
import { Button } from '@/components/ui/button'
import { campaignRewards, campaignState, type PublicCampaign } from '@/lib/benefits'
import { topicClaimKey } from './topicClaim'

const props = defineProps<{ campaign: PublicCampaign, now: number }>()
const ctx = inject(topicClaimKey, null)
const discount = computed(() => campaignRewards(props.campaign).some(r => r.type === 'discount'))
const disabledReason = computed(() => {
  const c = props.campaign
  const status = ctx?.claims.value
  if (!status) return '等待领取信息'
  if ((status.counts[c.id] ?? 0) >= c.perUserLimit) return discount.value ? '已享折扣' : '已领取'
  const state = campaignState(c, props.now)
  if (state !== '进行中') return state
  if (discount.value) return '新购时自动抵扣'
  if (c.automatic) return '达标后自动发放'
  if (c.triggerLabel && !status.available?.[c.id]) return '暂未达标或已领取'
  return ''
})
</script>
<template>
  <Button v-if="ctx && !ctx.member.value" as-child size="sm">
    <RouterLink :to="{path:'/login',query:{redirect:$route.fullPath}}">
      登录后参与
    </RouterLink>
  </Button>
  <Button v-else-if="ctx" size="sm" :disabled="!!disabledReason || !!ctx.pending.value" @click="ctx.claim(campaign)">
    {{ ctx.pending.value === campaign.id ? '领取中…' : disabledReason || (Number(campaign.price) > 0 ? '支付 $' + campaign.price + ' 并领取' : '立即领取') }}
  </Button>
  <span v-else class="text-muted-foreground text-sm">仅预览</span>
</template>

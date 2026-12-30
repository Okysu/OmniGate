<script setup lang="ts">
import type { Subscription } from '@/lib/types'
import { computed, ref, watch } from 'vue'
import { ArrowRightLeft } from '@lucide/vue'
import { toast } from 'vue-sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { useCurrency } from '@/composables/useCurrency'
import { billingApi } from '@/lib/endpoints'
import { errorMessage } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { weeklyFlexConfirmation } from '@/lib/quota'

const props = defineProps<{ subscription: Subscription, now?: number }>()
const emit = defineEmits<{ refresh: [] }>()
const { money } = useCurrency()
const rule = computed(() => props.subscription.rules[0])
const flex = computed(() => rule.value?.weeklyFlex)
const available = computed(() => weeklyFlexConfirmation(rule.value, props.now ?? Date.now()))
/** The backend counts what was used; every number on screen is what is left. */
const threshold = computed(() => {
  const left = Math.max(0, 100 - (flex.value?.triggerBps ?? 0) / 100)
  return left > 0 ? `剩余额度降到 ${left}% 或更低` : '额度用完'
})
const confirming = ref(false)
const saving = ref(false)

watch(() => JSON.stringify(available.value), () => {
  if (confirming.value && !saving.value) {
    confirming.value = false
    toast.info('窗口或提前使用条件已变化，请重新确认。')
    emit('refresh')
  }
})

async function activate() {
  if (saving.value || !confirming.value)
    return
  const offer = weeklyFlexConfirmation(rule.value, Date.now())
  if (!offer) {
    confirming.value = false
    emit('refresh')
    return
  }
  saving.value = true
  try {
    await billingApi.activateWeeklyFlex(props.subscription.id, offer)
    toast.success('弹性周额度已开启，下周按实际提前用量扣减')
  }
  catch (err) {
    toast.error(errorMessage(err))
  }
  finally {
    confirming.value = false
    saving.value = false
    emit('refresh')
  }
}
</script>

<template>
  <section v-if="flex && rule" class="flex flex-wrap items-center gap-3 rounded-lg border p-3 text-sm tabular-nums" aria-label="弹性周额度">
    <div class="min-w-40 flex-1 space-y-1">
      <div class="flex items-center gap-2 font-medium">
        <ArrowRightLeft class="text-action size-4 shrink-0" />
        <span v-if="flex.status === 'active'">已提前使用 {{ money(flex.spent) }} / {{ money(flex.cap) }}</span>
        <span v-else-if="flex.status === 'deducted'">上周已提前使用 {{ money(flex.spent) }}</span>
        <span v-else>弹性周额度</span>
      </div>
      <p class="text-muted-foreground text-xs leading-relaxed">
        <template v-if="flex.status === 'active'">
          优先使用本周基础额度。按当前用量，下周可用 {{ money(flex.nextLimit) }}。
        </template>
        <template v-else-if="flex.status === 'deducted'">
          本周上限已调整为 {{ money(rule.limit) }}，仅扣减这一次。
        </template>
        <template v-else-if="flex.status === 'paused'">
          当前暂停新开，原有额度和重置时间不变。
        </template>
        <template v-else-if="flex.status === 'cooldown' && flex.availableAt">
          账号冷却至 {{ formatDateTime(flex.availableAt) }}，之后本周{{ threshold }}时可以开启。
        </template>
        <template v-else-if="available || flex.status === 'standby'">
          {{ available ? '现在可以开启。' : `本周${threshold}时可手动开启。` }}
          最多可提前使用下周 {{ money(flex.cap) }} 额度（{{ flex.bps / 100 }}%），开启后冷却 {{ flex.cooldownDays }} 天。
        </template>
        <template v-else>
          额度已重置，请刷新页面。
        </template>
      </p>
    </div>
    <Button v-if="available" size="sm" :disabled="saving" @click="confirming = true">
      开启弹性额度
    </Button>
    <ConfirmDialog
      v-model:open="confirming" :title="`开启「${subscription.plan.name}」弹性周额度？`"
      confirm-text="确认开启" :loading="saving" :confirm-disabled="!available" @confirm="activate"
    >
      <p>先用完本周基础额度，再使用下周额度，最多提前使用 {{ flex.bps / 100 }}%。从确认开启起，账号下所有套餐共用 {{ flex.cooldownDays }} 天冷却期，即使没用到弹性额度也会计时。</p>
      <dl class="bg-muted/50 grid grid-cols-[1fr_auto] gap-2 rounded-lg p-3 tabular-nums">
        <dt>本周基础额度剩余</dt><dd class="text-foreground text-right font-medium">
          {{ money(rule.remaining) }}
        </dd>
        <dt>本周最多可多用</dt><dd class="text-foreground text-right font-medium">
          {{ money(flex.cap) }}
        </dd>
        <dt>全部提前使用后，下周可用</dt><dd class="text-foreground text-right font-medium">
          {{ money(flex.nextLimit) }}
        </dd>
        <dt>本周重置时间</dt><dd v-if="rule.resetsAt" class="text-right">
          {{ formatDateTime(rule.resetsAt) }}
        </dd>
      </dl>
      <p>下周只扣实际提前使用的部分。开启不扣钱包，不会自动续费。额度用完后仍按原有超额设置处理。</p>
    </ConfirmDialog>
  </section>
</template>

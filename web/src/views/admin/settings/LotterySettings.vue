<script setup lang="ts">
import type { LotteryConfig } from '@/lib/lottery'
import { computed, onMounted, ref } from 'vue'
import { Plus, Save, Trash2 } from '@lucide/vue'
import { toast } from 'vue-sonner'
import ErrorState from '@/components/ErrorState.vue'
import UnitInput from '@/components/UnitInput.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { useCurrency } from '@/composables/useCurrency'
import { errorMessage } from '@/lib/api'
import { lotteryApi } from '@/lib/lottery'

const config = ref<LotteryConfig>()
const { currency } = useCurrency()
const busy = ref(false)
const error = ref('')
const sum = computed(() => config.value?.prizes.reduce((n, p) => n + Number(p.percent), 0))
async function load() {
  try { config.value = await lotteryApi.config(); error.value = '' }
  catch (err) { error.value = errorMessage(err) }
}
onMounted(load)
async function save() {
  if (!config.value || busy.value)
    return
  busy.value = true
  try {
    config.value = await lotteryApi.save(config.value)
    error.value = ''
    toast.success('抽奖设置已保存')
  }
  catch (err) { error.value = errorMessage(err) }
  finally { busy.value = false }
}
</script>

<template>
  <ErrorState v-if="!config && error" :error="error" @retry="load" />
  <Skeleton v-else-if="!config" class="h-64 w-full rounded-xl" />
  <form v-else @submit.prevent="save">
    <SettingGroup title="每日消费抽奖" description="每人每天最多获得一次。降低门槛时，历史消费达标的日期也会补发次数。">
      <SettingRow label="每日消费门槛" for="lottery-threshold" description="0 表示当天有任意正额模型消费即可参与。">
        <UnitInput id="lottery-threshold" v-model="config.threshold" required inputmode="decimal" :prefix="currency?.symbol" />
      </SettingRow>
      <SettingRow layout="stacked" label="奖项" description="单次奖金最高 3 余额，概率合计须为 100%。">
        <div class="space-y-3">
          <div v-for="(prize, index) in config.prizes" :key="index" class="flex items-center gap-2">
            <UnitInput v-model="prize.amount" required inputmode="decimal" :prefix="currency?.symbol" :aria-label="`第 ${index + 1} 个奖项的奖金`" />
            <UnitInput :model-value="prize.percent" required type="number" min="1" max="100" step="1" suffix="%" :aria-label="`第 ${index + 1} 个奖项的概率`" @update:model-value="value => { prize.percent = Number(value) }" />
            <Button type="button" variant="ghost" size="icon" :aria-label="`移除第 ${index + 1} 个奖项`" @click="config.prizes.splice(index, 1)">
              <Trash2 />
            </Button>
          </div>
          <div class="flex items-center gap-4">
            <Button type="button" variant="outline" size="sm" @click="config.prizes.push({ amount: '1', percent: 1 })">
              <Plus />
              添加奖项
            </Button>
            <Progress :model-value="Math.min(100, sum ?? 0)" aria-label="概率合计" class="h-1.5 flex-1" :class="sum === 100 ? '*:data-[slot=progress-indicator]:bg-action' : '*:data-[slot=progress-indicator]:bg-amber-500'" />
            <span class="text-sm tabular-nums" :class="sum === 100 ? 'text-muted-foreground' : 'text-amber-700 dark:text-amber-400'">合计 {{ sum }}%</span>
          </div>
        </div>
      </SettingRow>
      <template #footer>
        <p v-if="error" role="alert" class="text-destructive mr-auto text-xs">
          {{ error }}
        </p>
        <Button type="submit" size="sm" :disabled="busy || sum !== 100">
          <Spinner v-if="busy" />
          <Save v-else />
          保存
        </Button>
      </template>
    </SettingGroup>
  </form>
</template>

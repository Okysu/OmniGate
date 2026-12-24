<script setup lang="ts">
import type { QuotaOverflow, RuleUsage } from '@/lib/types'
import { computed } from 'vue'
import { CircleAlert } from '@lucide/vue'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useCurrency } from '@/composables/useCurrency'
import { isCustomMeter } from '@/lib/customMeters'
import { exceededNote, formatMeterAmount, meterLabel, meterUnit, modelsSummary, resetInfo, ruleTitle, usageLevel, usageRatio, windowDescription } from '@/lib/quota'
import QuotaBar from './QuotaBar.vue'
import QuotaWindow from './QuotaWindow.vue'

const props = withDefaults(defineProps<{
  rule: RuleUsage
  /** Current time (ms) so a parent can tick relative times. */
  now?: number
  /** Only show the title, numbers and bar (tables / tiles). */
  compact?: boolean
  /** Whether the subscription is live (exceeded / reset notes only make sense then). */
  live?: boolean
  /** What happens once quota is used up (the owner's billing preference); null = unknown. */
  overflow?: QuotaOverflow | null
}>(), { now: undefined, compact: false, live: true, overflow: null })

const { money } = useCurrency()

const flow = computed(() => props.rule.window.kind === 'flow')
const isCharge = computed(() => props.rule.meter === 'charge')
const used = computed(() => formatMeterAmount(props.rule.meter, flow.value ? props.rule.remaining : props.rule.used, money))
const limit = computed(() => formatMeterAmount(props.rule.meter, props.rule.limit, money))
const unit = computed(() => meterUnit(props.rule.meter, props.rule))
const usageTitle = computed(() => isCharge.value
  ? `已用 ${money(props.rule.used)} / 上限 ${money(props.rule.limit)}，剩余 ${money(props.rule.remaining)}`
  : `已用 ${props.rule.used} / 上限 ${props.rule.limit} ${unit.value}，剩余 ${props.rule.remaining}`)
const ratio = computed(() => usageRatio(flow.value ? props.rule.remaining : props.rule.used, props.rule.limit))
const level = computed(() => (props.live ? usageLevel(props.rule) : 'ok'))
const title = computed(() => (flow.value ? `${ruleTitle(props.rule)} · 可用` : ruleTitle(props.rule)))
const barLabel = computed(() => (flow.value ? '可用额度' : ruleTitle(props.rule)))
const reset = computed(() => resetInfo(props.rule, props.now ?? Date.now()))
const detail = computed(() => {
  const parts: string[] = []
  if (isCustomMeter(props.rule.meter))
    parts.push(`插件计量「${meterLabel(props.rule.meter, props.rule)}」`)
  if (props.rule.models.length)
    parts.push(`仅计量 ${modelsSummary(props.rule.models, 3)}`)
  const weights = Object.entries(props.rule.modelWeights)
  if (weights.length)
    parts.push(`倍率 ${weights.map(([m, w]) => `${m} ×${w}`).join('、')}`)
  return parts.join(' · ')
})
</script>

<template>
  <div v-if="compact" class="min-w-0 space-y-1.5" :data-exceeded="live && rule.exceeded ? '' : undefined">
    <div class="flex items-baseline justify-between gap-2 text-xs">
      <span class="flex min-w-0 items-center gap-1 truncate font-medium">
        <CircleAlert v-if="live && rule.exceeded" class="text-destructive size-3.5 shrink-0" aria-hidden="true" />
        <span class="truncate">{{ title }}</span>
      </span>
      <span class="shrink-0 tabular-nums" :class="live && rule.exceeded ? 'text-destructive font-medium' : ''" :title="flow ? undefined : usageTitle">
        {{ used }} / {{ limit }}<span v-if="unit" class="text-muted-foreground ml-1">{{ unit }}</span>
      </span>
    </div>
    <QuotaBar :ratio="ratio" :level="level" :label="barLabel" size="sm" />
  </div>
  <div v-else class="min-w-0 space-y-1" :data-exceeded="live && rule.exceeded ? '' : undefined">
    <QuotaWindow
      :title="title"
      :used="used"
      :limit="limit"
      :unit="unit"
      :ratio="ratio"
      :level="level"
      :bar-label="barLabel"
      :usage-title="flow ? undefined : usageTitle"
    >
      <template v-if="live">
        <Tooltip v-if="reset.absolute">
          <TooltipTrigger as-child>
            <span tabindex="0" class="cursor-help">{{ reset.text }}</span>
          </TooltipTrigger>
          <TooltipContent>
            <p>重置时间：{{ reset.absolute }}</p>
            <p>{{ windowDescription(rule.window) }}</p>
          </TooltipContent>
        </Tooltip>
        <span v-else :title="windowDescription(rule.window)">{{ reset.text }}</span>
      </template>
      <span v-else>{{ windowDescription(rule.window) }}</span>
    </QuotaWindow>
    <p v-if="live && rule.exceeded" class="text-destructive text-xs" role="status">
      {{ flow ? '当前额度已用尽，恢复后可继续使用。' : exceededNote(overflow) }}
    </p>
    <p v-if="detail" class="text-muted-foreground text-xs">
      {{ detail }}
    </p>
  </div>
</template>

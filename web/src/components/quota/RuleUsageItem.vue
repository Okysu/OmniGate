<script setup lang="ts">
import type { RuleUsage } from '@/lib/types'
import { computed } from 'vue'
import { useCurrency } from '@/composables/useCurrency'
import { forecastNote } from '@/lib/quotaForecast'
import { formatMeterAmount, formatQuotaNumber, meterUnit, modelsSummary, remainingRatio, resetInfo, ruleTitle } from '@/lib/quota'
import QuotaMeter from './QuotaMeter.vue'

const props = withDefaults(defineProps<{
  rule: RuleUsage
  /** Current time (ms) so a parent can tick relative times. */
  now?: number
  /** Dense form for tables and lists. */
  compact?: boolean
  /** Whether the subscription is live; an ended one has no reset time. */
  live?: boolean
}>(), { now: undefined, compact: false, live: true })

const { money } = useCurrency()
const amount = (v: string) => formatMeterAmount(props.rule.meter, v, money)
const unit = computed(() => meterUnit(props.rule.meter, props.rule))
const reset = computed(() => (props.live ? resetInfo(props.rule, props.now ?? Date.now(), money) : null))
const note = computed(() => (props.live ? forecastNote(props.rule, props.now ?? Date.now(), money) : null))
/** What is left as tokens, at the recent mix of input, output and cache. */
const tokens = computed(() => {
  const n = props.rule.forecast?.remainingTokens
  return props.live && !props.compact && !props.rule.exceeded && n ? `约可用 ${formatQuotaNumber(n)} Token` : ''
})
/** Only conditions that differ between the rules of a plan. */
const scope = computed(() => {
  const parts: string[] = []
  if (props.rule.models.length)
    parts.push(`仅计 ${modelsSummary(props.rule.models, 3)}`)
  const weights = Object.entries(props.rule.modelWeights)
  if (weights.length)
    parts.push(`倍率 ${weights.map(([m, w]) => `${m} ×${w}`).join('、')}`)
  return parts.join(' · ')
})
</script>

<template>
  <QuotaMeter
    :title="ruleTitle(rule)"
    :remaining="remainingRatio(rule)"
    :left="amount(rule.remaining)"
    :total="unit ? `${amount(rule.limit)} ${unit}` : amount(rule.limit)"
    :reset="reset"
    :size="compact ? 'sm' : 'md'"
  >
    <!-- Dense lists only mention quotas that will not last. -->
    <p v-if="note && (!compact || note.warn)" class="text-xs" :class="note.warn ? 'text-warning' : 'text-muted-foreground'" :title="note.detail" data-testid="quota-forecast">
      {{ note.text }}
    </p>
    <p v-if="tokens" class="text-muted-foreground text-xs tabular-nums" title="按近 7 天的输入、输出与缓存用量折算，不含未来恢复的额度">
      {{ tokens }}
    </p>
    <p v-if="scope && !compact" class="text-muted-foreground text-xs">
      {{ scope }}
    </p>
  </QuotaMeter>
</template>

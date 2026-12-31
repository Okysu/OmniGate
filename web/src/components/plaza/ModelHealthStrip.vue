<script setup lang="ts">
import type { PlazaHealth, PlazaModelHealth } from '@/lib/types'
import { computed, ref } from 'vue'
import { formatMs } from '@/lib/format'
import { availabilityText, bucketRange, bucketText, heatClass, speedText } from '@/lib/plazaHealth'

/**
 * A model's last two hours on the platform's channels: availability, mean time to first token,
 * speed, and one heat cell per five minutes. Pointing at a cell shows its numbers in the line
 * below. `compact` leaves the caption out (phones).
 */
const props = defineProps<{ model: PlazaModelHealth, health: PlazaHealth, compact?: boolean }>()

const active = ref<number | null>(null)
const stats = computed(() => [
  { key: 'availability', label: '可用率', value: availabilityText(props.model.availability) },
  { key: 'ttft', label: '平均首字', value: formatMs(props.model.ttftMs) },
  { key: 'speed', label: '速度', value: speedText(props.model.tokensPerSecond) },
])
const idle = computed(() => props.model.availability == null)
const start = computed(() => bucketRange(props.health, 0).split('–')[0])
const summary = computed(() => idle.value
  ? '近 2 小时没有请求'
  : `近 2 小时：${stats.value.map(s => `${s.label} ${s.value}`).join('，')}`)
const line = computed(() => active.value == null
  ? null
  : { range: bucketRange(props.health, active.value), text: bucketText(props.model.buckets[active.value] ?? null) })
</script>

<template>
  <div class="min-w-0" :class="compact ? 'space-y-1.5' : 'space-y-2'" data-testid="model-health">
    <dl class="grid grid-cols-3 gap-2">
      <div v-for="s in stats" :key="s.key" class="min-w-0" :data-stat="s.key">
        <dt class="text-muted-foreground text-[11px]">
          {{ s.label }}
        </dt>
        <dd class="truncate text-sm font-medium tabular-nums" :class="s.value === '—' ? 'text-muted-foreground' : ''">
          {{ s.value }}
        </dd>
      </div>
    </dl>
    <div class="relative z-10 -mt-1 mb-0 flex h-7 items-stretch py-1" role="img" :aria-label="summary" @pointerleave="active = null">
      <span
        v-for="(b, i) in model.buckets" :key="i" class="flex min-w-0 flex-1 px-px first:pl-0 last:pr-0"
        data-testid="health-cell" @pointerenter="active = i"
      >
        <span class="w-full rounded-[3px] transition-opacity" :class="[heatClass(b?.availability), active != null && active !== i ? 'opacity-55' : '']" />
      </span>
    </div>
    <p v-if="!compact || line" class="text-muted-foreground flex h-4 items-center justify-between gap-2 text-[11px] whitespace-nowrap tabular-nums" aria-hidden="true">
      <template v-if="line">
        <span>{{ line.range }}</span>
        <span class="text-foreground truncate">{{ line.text }}</span>
      </template>
      <template v-else>
        <span>{{ start }}</span>
        <span v-if="idle">近 2 小时没有请求</span>
        <span>现在</span>
      </template>
    </p>
  </div>
</template>

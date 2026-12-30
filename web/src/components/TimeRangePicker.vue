<script setup lang="ts">
import { Label } from '@/components/ui/label'
import DateTimePicker from '@/components/DateTimePicker.vue'
import type { RangePreset } from '@/lib/timeRange'
import { computed, ref, watch } from 'vue'
import { CalendarDays, Check } from '@lucide/vue'
import FilterPill from '@/components/filters/FilterPill.vue'
import { Button } from '@/components/ui/button'
import { fromLocalInput, presetRange, RANGE_PRESET_LABELS, toLocalInput, validateRange } from '@/lib/timeRange'

/**
 * Time range pill: presets on top, a custom range below. A custom range only takes effect
 * once it is valid and applied, so the page never jumps while typing.
 */
const props = withDefaults(defineProps<{
  presets?: RangePreset[]
  /** Current custom range (local `datetime-local` values). */
  customFrom?: string
  customTo?: string
}>(), {
  presets: () => ['1h', '24h', '7d', 'custom'],
  customFrom: '',
  customTo: '',
})
const preset = defineModel<RangePreset>('preset', { required: true })
const emit = defineEmits<{ apply: [range: { from: string, to: string, fromLocal: string, toLocal: string }] }>()

const open = ref(false)
const from = ref(props.customFrom)
const to = ref(props.customTo)
const error = ref<string | null>(null)
watch(() => [props.customFrom, props.customTo], ([f, t]) => {
  from.value = f ?? ''
  to.value = t ?? ''
})

/** A custom range starts from the range on screen. */
watch(open, (v) => {
  if (!v || from.value || to.value || preset.value === 'custom')
    return
  const r = presetRange(preset.value)
  from.value = toLocalInput(r.from)
  to.value = toLocalInput(r.to)
})

watch([from, to], () => {
  error.value = null
})

const quick = computed(() => props.presets.filter(p => p !== 'custom'))
const short = (v: string) => v.slice(5).replace('-', '/').replace('T', ' ')
const text = computed(() => (preset.value === 'custom' && props.customFrom && props.customTo
  ? `${short(props.customFrom)} 至 ${short(props.customTo)}`
  : RANGE_PRESET_LABELS[preset.value]))

function pick(p: RangePreset) {
  preset.value = p
  open.value = false
}
function apply() {
  const f = fromLocalInput(from.value)
  const t = fromLocalInput(to.value)
  error.value = validateRange(f, t)
  if (error.value || !f || !t)
    return
  emit('apply', { from: f, to: t, fromLocal: from.value, toLocal: to.value })
  open.value = false
}
</script>

<template>
  <FilterPill v-model:open="open" label="时间范围" :value="text" :icon="CalendarDays" required content-class="w-72 gap-0 p-1">
    <button
      v-for="p in quick" :key="p" type="button"
      class="hover:bg-muted focus-visible:bg-muted flex h-8 items-center justify-between rounded-md px-2.5 text-left text-sm outline-none"
      :aria-pressed="preset === p" @click="pick(p)"
    >
      {{ RANGE_PRESET_LABELS[p] }}
      <Check v-if="preset === p" class="text-action size-4" aria-hidden="true" />
    </button>
    <form v-if="presets.includes('custom')" class="mt-1 space-y-2 border-t p-2.5" @submit.prevent="apply">
      <div class="grid grid-cols-[2.5rem_1fr] items-center gap-2 text-sm">
        <Label for="range-from" class="font-normal">开始</Label><DateTimePicker id="range-from" v-model="from" class="h-8" />
      </div>
      <div class="grid grid-cols-[2.5rem_1fr] items-center gap-2 text-sm">
        <Label for="range-to" class="font-normal">结束</Label><DateTimePicker id="range-to" v-model="to" :min="from" default-time="23:59" class="h-8" />
      </div>
      <p v-if="error" class="text-destructive text-xs" role="alert">
        {{ error }}
      </p>
      <Button type="submit" size="sm" variant="outline" class="w-full">
        使用自定义范围
      </Button>
    </form>
  </FilterPill>
</template>

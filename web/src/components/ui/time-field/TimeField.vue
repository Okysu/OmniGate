<script setup lang="ts">
import type { TimeValue } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { Time } from '@internationalized/date'
import { TimeFieldInput, TimeFieldRoot } from 'reka-ui'
import { shallowRef, watch } from 'vue'
import { cn } from '@/lib/utils'

/** Time of day as `HH:mm` (or `HH:mm:ss`), typed segment by segment. '' while incomplete. */
defineOptions({ inheritAttrs: false })
const props = defineProps<{
  id?: string
  modelValue?: string
  seconds?: boolean
  disabled?: boolean
  class?: HTMLAttributes['class']
}>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

function parse(v: string | undefined) {
  const m = /^([01]\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?/.exec(v ?? '')
  return m ? new Time(Number(m[1]), Number(m[2]), Number(m[3] ?? 0)) : undefined
}
const pad = (n: number) => String(n).padStart(2, '0')
function format(v: TimeValue | null | undefined) {
  if (!v)
    return ''
  return [v.hour, v.minute, ...(props.seconds ? [v.second] : [])].map(pad).join(':')
}

const value = shallowRef<TimeValue | undefined>(parse(props.modelValue))
watch(() => props.modelValue, (v) => {
  // What was just typed comes back as the same text: keep the segment being edited.
  if ((v ?? '') !== format(value.value))
    value.value = parse(v)
})
function onUpdate(v: TimeValue | null | undefined) {
  value.value = v ?? undefined
  emit('update:modelValue', format(v))
}
</script>

<template>
  <TimeFieldRoot
    :id="id"
    v-slot="{ segments }"
    v-bind="$attrs"
    :model-value="value"
    :granularity="seconds ? 'second' : 'minute'"
    :hour-cycle="24"
    :disabled="disabled"
    locale="zh-CN"
    data-slot="time-field"
    :class="cn(
      'dark:bg-input/30 border-input focus-within:border-ring focus-within:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive flex h-9 w-full min-w-0 items-center rounded-md border bg-transparent px-2.5 text-base tabular-nums shadow-xs transition-[color,box-shadow] focus-within:ring-3 aria-invalid:ring-3 data-disabled:pointer-events-none data-disabled:opacity-50 md:text-sm',
      props.class,
    )"
    @update:model-value="onUpdate"
  >
    <TimeFieldInput
      v-for="(s, i) in segments" :key="i" :part="s.part"
      :class="s.part === 'literal' ? 'text-muted-foreground px-0.5' : 'focus:bg-action focus:text-action-foreground data-placeholder:text-muted-foreground rounded-sm px-0.5 caret-transparent outline-none'"
    >
      {{ s.value }}
    </TimeFieldInput>
  </TimeFieldRoot>
</template>

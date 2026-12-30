<script setup lang="ts">
import type { DateValue } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { CalendarDays } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Calendar } from '@/components/ui/calendar'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { TimeField } from '@/components/ui/time-field'
import { clockText, dateOf, dateTimeLabel, timeOf, withDate } from '@/lib/dateTimeText'
import { cn } from '@/lib/utils'

/**
 * Date (and time) in a calendar popover. The value is wall-clock text, `YYYY-MM-DDTHH:mm`
 * (`YYYY-MM-DD` with `dateOnly`), '' when empty; the form decides which time zone it is in.
 */
defineOptions({ inheritAttrs: false })
const props = withDefaults(defineProps<{
  id?: string
  modelValue?: string | null
  /** Earliest allowed value, same format. */
  min?: string
  /** Only times after now, measured each time the picker opens. */
  future?: boolean
  /** Zone of the value, for 「现在」 and `future`; the browser's zone when omitted. */
  timeZone?: string
  dateOnly?: boolean
  seconds?: boolean
  /** Time used when a day is picked first. */
  defaultTime?: string
  placeholder?: string
  /** No 清除 button. */
  required?: boolean
  disabled?: boolean
  class?: HTMLAttributes['class']
}>(), { id: undefined, modelValue: '', min: undefined, timeZone: undefined, defaultTime: '00:00', placeholder: undefined, class: undefined })
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const open = ref(false)
const text = computed(() => props.modelValue ?? '')
const date = computed(() => dateOf(text.value))
const nowText = (offset = 0) => clockText(new Date(Date.now() + offset), props.timeZone).slice(0, props.dateOnly ? 10 : props.seconds ? 19 : 16)
const soonest = ref('')
const minText = computed(() => (props.future ? soonest.value : props.min))
const minDate = computed(() => dateOf(minText.value))
/** "Now" is offered only where it is allowed. */
const nowAllowed = ref(true)
watch(open, (v) => {
  if (!v)
    return
  soonest.value = nowText(60_000)
  nowAllowed.value = !props.future && (!props.min || nowText() >= props.min)
})

function pickDate(d: DateValue | DateValue[] | undefined) {
  if (!d || Array.isArray(d))
    return
  if (props.dateOnly) {
    emit('update:modelValue', d.toString().slice(0, 10))
    open.value = false
    return
  }
  emit('update:modelValue', withDate(d, text.value, props.defaultTime, minText.value))
}
function pickTime(t: string) {
  // Half-typed times are not a value yet; the last complete one stays.
  if (t && date.value)
    emit('update:modelValue', `${date.value.toString()}T${t}`)
}
function pickNow() {
  emit('update:modelValue', nowText())
  if (props.dateOnly)
    open.value = false
}
function clear() {
  emit('update:modelValue', '')
  open.value = false
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button
        :id="id" type="button" variant="outline" :disabled="disabled" v-bind="$attrs"
        :class="cn('w-full min-w-0 justify-between px-2.5 font-normal tabular-nums', !text && 'text-muted-foreground', props.class)"
      >
        <span class="truncate">{{ text ? dateTimeLabel(text) : placeholder ?? (dateOnly ? '选择日期' : '选择日期和时间') }}</span>
        <CalendarDays class="text-muted-foreground" aria-hidden="true" />
      </Button>
    </PopoverTrigger>
    <PopoverContent align="start" class="w-auto gap-0 p-0" @click.stop>
      <Calendar
        :model-value="date" :default-placeholder="date ?? minDate" :min-value="minDate" locale="zh-CN" :week-starts-on="1"
        fixed-weeks prevent-deselect initial-focus @update:model-value="pickDate"
      />
      <div class="flex items-center gap-1 border-t p-2">
        <TimeField
          v-if="!dateOnly" class="mr-auto h-8 w-auto" aria-label="时间" :seconds="seconds" :disabled="!date"
          :model-value="timeOf(text)" @update:model-value="pickTime"
        />
        <Button v-if="!required && text" type="button" variant="ghost" size="sm" @click="clear">
          清除
        </Button>
        <Button v-if="nowAllowed" type="button" variant="ghost" size="sm" :class="dateOnly ? 'ml-auto' : ''" @click="pickNow">
          {{ dateOnly ? '今天' : '现在' }}
        </Button>
        <Button v-if="!dateOnly" type="button" size="sm" :disabled="!date" @click="open = false">
          完成
        </Button>
      </div>
    </PopoverContent>
  </Popover>
</template>

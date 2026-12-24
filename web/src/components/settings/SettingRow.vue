<script setup lang="ts">
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel, FieldTitle } from '@/components/ui/field'

/**
 * One setting: what it is on the left, its control on the right. `switch` keeps the
 * control inline on every width, `stacked` gives wide controls the full row.
 */
withDefaults(defineProps<{
  label: string
  /** id of the control, for the label's `for`. */
  for?: string
  description?: string
  error?: string | null
  layout?: 'row' | 'switch' | 'stacked'
}>(), { for: undefined, description: undefined, error: undefined, layout: 'row' })
</script>

<template>
  <Field
    class="px-6 py-5"
    :data-invalid="error ? true : undefined"
    :class="{
      'grid gap-x-10 gap-y-3 @xl/settings:grid-cols-[minmax(0,1fr)_minmax(0,20rem)] @xl/settings:items-start': layout === 'row',
      'flex-row items-start justify-between gap-6 *:w-auto': layout === 'switch',
      'gap-4': layout === 'stacked',
    }"
  >
    <FieldContent class="min-w-0 gap-1.5">
      <div class="flex min-h-5 flex-wrap items-center gap-2">
        <FieldLabel v-if="$props.for" :for="$props.for">
          {{ label }}
        </FieldLabel>
        <FieldTitle v-else>
          {{ label }}
        </FieldTitle>
        <slot name="badge" />
      </div>
      <FieldDescription v-if="description || $slots.description" class="mt-0! max-w-prose text-[13px] leading-relaxed">
        <slot name="description">
          {{ description }}
        </slot>
      </FieldDescription>
      <FieldError v-if="error" class="text-[13px]">
        {{ error }}
      </FieldError>
    </FieldContent>
    <div :class="layout === 'switch' ? 'flex min-h-5 w-auto! shrink-0 items-center' : 'min-w-0'">
      <slot />
    </div>
  </Field>
</template>

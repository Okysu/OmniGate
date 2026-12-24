<script setup lang="ts">
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'

defineProps<{
  label?: string
  /** id of the control, for the label's `for`. */
  for?: string
  hint?: string
  error?: string | null
  required?: boolean
}>()
</script>

<template>
  <Field class="gap-2" :data-invalid="error ? true : undefined">
    <FieldLabel v-if="label" :for="$props.for" class="gap-1">
      {{ label }}<span v-if="required" class="text-destructive" aria-hidden="true">*</span>
    </FieldLabel>
    <!-- Keeps switches and buttons at their own width inside the stretched field. -->
    <div class="min-w-0 space-y-2">
      <slot />
    </div>
    <FieldError v-if="error" class="text-xs">
      {{ error }}
    </FieldError>
    <FieldDescription v-else-if="hint || $slots.hint" class="mt-0! text-xs leading-relaxed">
      <slot name="hint">
        {{ hint }}
      </slot>
    </FieldDescription>
  </Field>
</template>

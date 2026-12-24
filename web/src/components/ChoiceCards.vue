<script setup lang="ts" generic="T extends string">
import { useId } from 'vue'
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'

/** One choice out of a few, each explained on its own card. */
defineProps<{ options: { value: T, title: string, description?: string }[], label?: string, disabled?: boolean, testid?: string }>()
const model = defineModel<T | ''>({ required: true })
const id = useId()
</script>

<template>
  <RadioGroup :model-value="model" :aria-label="label" :disabled="disabled" class="gap-3" @update:model-value="v => (model = v as T)">
    <FieldLabel v-for="o in options" :key="o.value" :for="`${id}-${o.value}`" class="hover:bg-muted/50 has-data-checked:border-action has-data-checked:bg-action/5 dark:has-data-checked:border-action dark:has-data-checked:bg-action/10 cursor-pointer" :data-testid="testid ? `${testid}-${o.value}` : undefined">
      <Field orientation="horizontal" class="h-full">
        <FieldContent>
          <FieldTitle>{{ o.title }}</FieldTitle>
          <FieldDescription v-if="o.description" class="text-xs leading-relaxed">
            {{ o.description }}
          </FieldDescription>
        </FieldContent>
        <RadioGroupItem :id="`${id}-${o.value}`" :value="o.value" class="data-checked:border-action data-checked:bg-action dark:data-checked:bg-action" />
      </Field>
    </FieldLabel>
  </RadioGroup>
</template>

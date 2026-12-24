<script setup lang="ts">
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from '@/components/ui/input-group'

/** Number / amount input with its unit inside the field (currency sign, 秒, 字符…). */
defineOptions({ inheritAttrs: false })
defineProps<{ prefix?: string, suffix?: string, disabled?: boolean }>()
const model = defineModel<string | number>()
</script>

<template>
  <InputGroup :data-disabled="disabled || undefined">
    <InputGroupAddon v-if="prefix">
      <InputGroupText>{{ prefix }}</InputGroupText>
    </InputGroupAddon>
    <InputGroupInput v-bind="$attrs" v-model="model" :disabled="disabled" class="tabular-nums" />
    <InputGroupAddon v-if="suffix" align="inline-end">
      <InputGroupText>{{ suffix }}</InputGroupText>
    </InputGroupAddon>
  </InputGroup>
</template>

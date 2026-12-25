<script setup lang="ts">
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
defineProps<{ label: string; options: Record<string, string> }>()
const model = defineModel<string>({ required: true })
</script>
<template>
  <Select v-model="model">
    <SelectTrigger class="w-full" :aria-label="label">
      <SelectValue />
    </SelectTrigger>
    <SelectContent>
      <SelectItem v-for="(name, key) in options" :key="key" :value="key">
        {{ name }}
      </SelectItem>
    </SelectContent>
  </Select>
</template>

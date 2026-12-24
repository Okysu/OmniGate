<script setup lang="ts">
import TagsInput from '@/components/TagsInput.vue'
import { isValidDomain, parseDomains } from '@/lib/settingsForm'

/** Email domains as tags: Enter, comma, space or paste adds; Backspace on empty input removes the last. */
defineProps<{ id?: string, invalid?: boolean }>()
const model = defineModel<string[]>({ required: true })
</script>

<template>
  <TagsInput
    :id="id"
    v-model="model"
    class="font-mono text-xs"
    :invalid="invalid"
    :valid="isValidDomain"
    :parse="parseDomains"
    :delimiter="/[\s,，;；]/"
    placeholder="example.com，回车添加"
  />
</template>

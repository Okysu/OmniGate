<script setup lang="ts">
import type { User } from '@/lib/types'
import { computed, ref } from 'vue'
import UserPicker from '@/components/UserPicker.vue'
import FilterPill from './FilterPill.vue'

/** Pick one user. `name` labels an id that came from the URL. */
const props = withDefaults(defineProps<{ name?: string }>(), { name: undefined })
const model = defineModel<string>({ required: true })
const open = ref(false)
const picked = ref<{ id: string, name: string } | null>(null)
const text = computed(() => {
  if (!model.value)
    return ''
  return (picked.value?.id === model.value ? picked.value.name : props.name) ?? `${model.value.slice(0, 8)}…`
})
function onPick(u: User | null) {
  if (u)
    picked.value = { id: u.id, name: u.displayName }
  open.value = false
}
</script>

<template>
  <FilterPill v-model:open="open" label="用户" :value="text" content-class="w-80 p-3" @clear="model = ''">
    <UserPicker :model-value="model ? [model] : []" :multiple="false" @update:model-value="v => (model = v[0] ?? '')" @pick="onPick" />
  </FilterPill>
</template>

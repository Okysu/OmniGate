<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import FilterPill from './FilterPill.vue'

/** A typed value (ID, path, minimum). Applied with Enter or the button, not per keystroke. */
const props = withDefaults(defineProps<{
  label: string
  placeholder?: string
  number?: boolean
  defaultOpen?: boolean
}>(), { placeholder: '', number: false, defaultOpen: false })
const model = defineModel<string>({ required: true })
const emit = defineEmits<{ closed: [] }>()

const open = ref(false)
const draft = ref('')
onMounted(() => {
  if (props.defaultOpen)
    open.value = true
})
watch(open, (v) => {
  if (v)
    draft.value = model.value
  else
    emit('closed')
})
function apply() {
  model.value = String(draft.value).trim()
  open.value = false
}
</script>

<template>
  <FilterPill v-model:open="open" :label="label" :value="model" content-class="w-72 p-2" @clear="model = ''">
    <form class="flex gap-2" @submit.prevent="apply">
      <Input v-model="draft" :type="number ? 'number' : 'text'" :min="number ? 0 : undefined" :placeholder="placeholder || label" :aria-label="label" class="h-8" autofocus />
      <Button type="submit" size="sm">
        应用
      </Button>
    </form>
  </FilterPill>
</template>

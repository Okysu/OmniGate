<script setup lang="ts">
import { TagsInput, TagsInputInput, TagsInputItem, TagsInputItemDelete, TagsInputItemText } from '@/components/ui/tags-input'
import { normalizeTags, parseTags } from '@/lib/modelInfoForm'

/**
 * Free-text tags: Enter, comma or paste adds; Backspace on an empty input removes the
 * last tag. Duplicates (case-insensitive) are dropped. Tags that do not pass stay
 * visible and are highlighted so the validation message has something to point at.
 */
const props = withDefaults(defineProps<{
  id?: string
  invalid?: boolean
  placeholder?: string
  /** Highlight tags longer than this. */
  maxLength?: number
  /** Highlight tags this rejects. */
  valid?: (tag: string) => boolean
  /** Splits typed / pasted text into tags. */
  parse?: (text: string) => string[]
  /** What ends a tag while typing. */
  delimiter?: RegExp
}>(), {
  id: undefined,
  invalid: false,
  placeholder: '输入后回车添加',
  maxLength: undefined,
  valid: undefined,
  parse: parseTags,
  delimiter: () => /[,，;；\n]/,
})
const model = defineModel<string[]>({ required: true })

function update(tags: unknown[]) {
  model.value = normalizeTags(tags.flatMap(t => props.parse(String(t))))
}
function onPaste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text') ?? ''
  if (!/[\s,，;；]/.test(text.trim()))
    return
  const input = e.target as HTMLInputElement
  const add = props.parse(input.value + text)
  if (add.length < 2 && !props.delimiter.test(text))
    return
  e.preventDefault()
  update([...model.value, ...add])
  input.value = ''
}
function bad(t: string) {
  return (props.maxLength !== undefined && t.length > props.maxLength) || (props.valid ? !props.valid(t) : false)
}
</script>

<template>
  <TagsInput
    :model-value="model"
    :delimiter="delimiter"
    add-on-blur
    class="dark:bg-input/30 min-h-9 w-full gap-1.5"
    :aria-invalid="invalid || undefined"
    @update:model-value="update"
    @keydown.enter.prevent
  >
    <TagsInputItem v-for="t in model" :key="t" :value="t" class="h-6 max-w-full" :class="bad(t) ? 'bg-destructive/10 text-destructive' : ''">
      <TagsInputItemText class="truncate" />
      <TagsInputItemDelete :aria-label="`移除 ${t}`" />
    </TagsInputItem>
    <TagsInputInput :id="id" class="min-w-32" :placeholder="placeholder" autocomplete="off" :aria-invalid="invalid || undefined" @paste="onPaste" />
  </TagsInput>
</template>

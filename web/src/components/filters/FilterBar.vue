<script setup lang="ts">
import { useEventListener } from '@vueuse/core'
import { useTemplateRef } from 'vue'
import { Search, X } from '@lucide/vue'
import { Button } from '@/components/ui/button'

/**
 * The one filter bar of every list: search (press / to focus, Esc to clear), filter
 * pills, a reset once anything is set, and room for tools on the right (`end`).
 */
const props = withDefaults(defineProps<{
  placeholder?: string
  /** Anything set besides the search text. */
  active?: boolean
}>(), { placeholder: '搜索', active: false })
const search = defineModel<string>('search')
const emit = defineEmits<{ clear: [] }>()
const input = useTemplateRef<HTMLInputElement>('input')

useEventListener('keydown', (e: KeyboardEvent) => {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || !input.value?.offsetParent)
    return
  const t = e.target as HTMLElement
  if (t.isContentEditable || /^(?:INPUT|TEXTAREA|SELECT)$/.test(t.tagName) || document.querySelector('[role="dialog"], [role="alertdialog"]'))
    return
  e.preventDefault()
  input.value.focus()
  input.value.select()
})
function onEscape(e: KeyboardEvent) {
  if (search.value) {
    e.stopPropagation()
    search.value = ''
  }
  else {
    input.value?.blur()
  }
}
function clear() {
  if (search.value !== undefined)
    search.value = ''
  if (props.active)
    emit('clear')
}
</script>

<template>
  <div class="flex flex-wrap items-center gap-2" role="search">
    <label v-if="search !== undefined" class="group bg-muted/60 focus-within:bg-background focus-within:border-action hover:bg-muted relative flex h-8 w-full items-center rounded-full border border-transparent transition-colors sm:w-64">
      <Search class="text-muted-foreground pointer-events-none absolute left-3 size-3.5" aria-hidden="true" />
      <input
        ref="input" v-model="search" type="text" :placeholder="placeholder" :aria-label="placeholder" aria-keyshortcuts="/"
        class="placeholder:text-muted-foreground h-full w-full min-w-0 rounded-full bg-transparent pr-8 pl-8.5 text-base outline-none md:text-sm"
        @keydown.esc="onEscape"
      >
      <button v-if="search" type="button" class="text-muted-foreground hover:text-foreground absolute right-1 flex size-6 items-center justify-center rounded-full" aria-label="清空搜索" @click="search = ''">
        <X class="size-3.5" aria-hidden="true" />
      </button>
      <kbd v-else class="text-muted-foreground pointer-events-none absolute right-3 hidden font-sans text-xs group-focus-within:hidden md:inline" aria-hidden="true">/</kbd>
    </label>
    <slot />
    <Button v-if="active || search" variant="ghost" size="sm" class="text-muted-foreground rounded-full" @click="clear">
      清除
    </Button>
    <div v-if="$slots.end" class="ml-auto flex items-center gap-2">
      <slot name="end" />
    </div>
  </div>
</template>

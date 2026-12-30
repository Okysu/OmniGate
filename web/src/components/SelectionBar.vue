<script setup lang="ts">
import { useEventListener } from '@vueuse/core'
import { X } from '@lucide/vue'

/**
 * Actions for the selected rows. Floats over the bottom of the page, so selecting never
 * moves the table and the actions stay in reach on long lists. Esc cancels.
 */
defineOptions({ inheritAttrs: false })
const props = defineProps<{ count: number, unit: string }>()
const emit = defineEmits<{ clear: [] }>()

useEventListener('keydown', (e: KeyboardEvent) => {
  if (e.key === 'Escape' && !e.defaultPrevented && props.count > 0
    && !document.querySelector('[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"]'))
    emit('clear')
})
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-200 ease-out motion-reduce:transition-none" enter-from-class="translate-y-3 opacity-0"
      leave-active-class="transition duration-150 ease-in motion-reduce:transition-none" leave-to-class="translate-y-3 opacity-0"
    >
      <div v-if="count > 0" class="pointer-events-none fixed inset-x-0 bottom-5 z-40 flex justify-center px-3">
        <div class="bg-popover pointer-events-auto flex max-w-full items-center gap-1.5 overflow-x-auto rounded-full border py-1.5 pr-2 pl-4 shadow-lg" role="toolbar" v-bind="$attrs" aria-label="批量操作">
          <span class="mr-2 shrink-0 text-sm whitespace-nowrap" aria-live="polite">已选 <strong class="tabular-nums">{{ count }}</strong> {{ unit }}</span>
          <div class="flex shrink-0 items-center gap-1 [&_button]:rounded-full">
            <slot />
          </div>
          <button type="button" class="text-muted-foreground hover:bg-muted hover:text-foreground ml-1 flex size-8 shrink-0 items-center justify-center rounded-full transition-colors" aria-label="取消选择" title="取消选择（Esc）" @click="emit('clear')">
            <X class="size-4" aria-hidden="true" />
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

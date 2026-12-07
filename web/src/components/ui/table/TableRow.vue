<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <tr
    data-slot="table-row"
    :class="cn('hover:bg-muted/45 data-[state=selected]:bg-muted border-border/80 border-b transition-colors duration-120 has-aria-expanded:bg-muted/45', props.class)"
  >
    <slot />
  </tr>
</template>

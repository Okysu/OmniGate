<script setup lang="ts">
import { computed } from 'vue'

/** Monogram for a model vendor (first character). */
const props = withDefaults(defineProps<{ vendor: string, model: string, size?: 'sm' | 'md' | 'lg' }>(), { size: 'md' })

const source = computed(() => props.vendor.trim() || props.model)
const letter = computed(() => [...source.value][0]?.toUpperCase() ?? '?')
const sizeClass = computed(() => ({ sm: 'size-8 text-sm', md: 'size-10 text-base', lg: 'size-12 text-lg' }[props.size]))
</script>

<template>
  <span class="flex shrink-0 items-center justify-center bg-muted rounded-lg font-semibold select-none" :class="sizeClass" aria-hidden="true">
    {{ letter }}
  </span>
</template>

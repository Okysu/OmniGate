<script setup lang="ts">
import { computed } from 'vue'
import { vendorIcon } from '@/lib/vendorIcons'

/** Logo of a model's vendor; unknown vendors get a monogram. */
const props = withDefaults(defineProps<{ vendor: string, model: string, size?: 'sm' | 'md' | 'lg' }>(), { size: 'md' })

const icon = computed(() => vendorIcon(props.vendor, props.model))
const letter = computed(() => [...(props.vendor.trim() || props.model)][0]?.toUpperCase() ?? '?')
const sizeClass = computed(() => ({ sm: 'size-8 text-sm', md: 'size-10 text-base', lg: 'size-12 text-lg' }[props.size]))
const iconClass = computed(() => ({ sm: 'size-5', md: 'size-6', lg: 'size-7' }[props.size]))
</script>

<template>
  <span class="flex shrink-0 items-center justify-center bg-muted rounded-lg font-semibold select-none" :class="sizeClass" aria-hidden="true" :data-vendor-icon="icon?.id">
    <span
      v-if="icon?.mono" class="bg-foreground" :class="iconClass"
      :style="{ maskImage: `url(&quot;${icon.url}&quot;)`, maskSize: 'contain', maskRepeat: 'no-repeat', maskPosition: 'center' }"
    />
    <img v-else-if="icon" :src="icon.url" alt="" :class="iconClass" draggable="false">
    <template v-else>{{ letter }}</template>
  </span>
</template>

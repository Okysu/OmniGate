<script setup lang="ts">
/** One bordered block of StatTile cells. `columns` holds the grid-cols classes. */
defineProps<{ columns: string }>()
</script>

<template>
  <div class="bg-card overflow-hidden rounded-xl border">
    <div class="-mr-px -mb-px grid" :class="columns">
      <slot />
    </div>
  </div>
</template>

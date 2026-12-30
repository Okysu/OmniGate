<script setup lang="ts">
defineProps<{ title: string, description?: string }>()
</script>

<template>
  <header class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
    <div class="min-w-0 space-y-1">
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 class="text-xl leading-8 font-semibold sm:text-[22px]">
          {{ title }}
        </h1>
        <slot name="badge" />
      </div>
      <p v-if="description" class="text-muted-foreground max-w-2xl text-sm">
        {{ description }}
      </p>
    </div>
    <div v-if="$slots.actions" class="flex shrink-0 flex-wrap items-center gap-2">
      <slot name="actions" />
    </div>
  </header>
</template>

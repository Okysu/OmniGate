<script setup lang="ts">
defineProps<{ title: string, description?: string }>()
</script>

<template>
  <div class="border-border/70 flex flex-col gap-4 border-b pb-5 sm:flex-row sm:items-end sm:justify-between">
    <div class="min-w-0 space-y-1.5">
      <div class="flex flex-wrap items-center gap-2.5">
        <h1 class="text-2xl leading-tight font-semibold tracking-tight sm:text-[28px]">
          {{ title }}
        </h1>
        <slot name="badge" />
      </div>
      <p v-if="description" class="text-muted-foreground max-w-2xl text-sm leading-relaxed sm:text-[15px]">
        {{ description }}
      </p>
    </div>
    <div v-if="$slots.actions" class="flex shrink-0 flex-wrap items-center gap-2">
      <slot name="actions" />
    </div>
  </div>
</template>

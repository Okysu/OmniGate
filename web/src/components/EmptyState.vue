<script setup lang="ts">
import type { Component } from 'vue'
import { Inbox } from '@lucide/vue'

withDefaults(defineProps<{ title: string, description?: string, icon?: Component }>(), {
  description: undefined,
  icon: () => Inbox,
})
</script>

<template>
  <div class="flex flex-col items-center justify-center gap-3.5 px-4 py-12 text-center">
    <span class="bg-muted border-border text-muted-foreground flex size-11 items-center justify-center rounded-xl border">
      <component :is="icon" class="size-5" />
    </span>
    <div class="space-y-1">
      <p class="text-[15px] font-semibold tracking-tight">
        {{ title }}
      </p>
      <p v-if="description" class="text-muted-foreground max-w-md text-sm leading-relaxed">
        {{ description }}
      </p>
    </div>
    <slot />
  </div>
</template>

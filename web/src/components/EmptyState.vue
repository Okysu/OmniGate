<script setup lang="ts">
import type { Component } from 'vue'
import { Inbox } from '@lucide/vue'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'

withDefaults(defineProps<{ title: string, description?: string, icon?: Component }>(), {
  description: undefined,
  icon: () => Inbox,
})
</script>

<template>
  <Empty class="px-4 py-12">
    <EmptyHeader>
      <EmptyMedia variant="icon" class="text-muted-foreground bg-muted size-11 rounded-full">
        <component :is="icon" />
      </EmptyMedia>
      <EmptyTitle>{{ title }}</EmptyTitle>
      <EmptyDescription v-if="description">
        {{ description }}
      </EmptyDescription>
    </EmptyHeader>
    <EmptyContent v-if="$slots.default">
      <slot />
    </EmptyContent>
  </Empty>
</template>

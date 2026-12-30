<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { SidebarTrigger } from '@/components/ui/sidebar'

/** Small screens only: the sidebar holds everything else. */
const route = useRoute()
const pageTitle = computed(() => route.meta.title ?? '')
</script>

<template>
  <header class="bg-background/90 sticky top-0 z-40 flex h-(--header-height) shrink-0 items-center gap-2 border-b px-3 backdrop-blur md:hidden">
    <SidebarTrigger />
    <span class="truncate text-sm font-medium">{{ pageTitle }}</span>
  </header>
</template>

<script setup lang="ts">
import { ChevronRight } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'

/** A small "show more" row for secondary details. */
defineProps<{ title?: string, defaultOpen?: boolean }>()
</script>

<template>
  <Collapsible :default-open="defaultOpen">
    <CollapsibleTrigger as-child>
      <Button type="button" variant="ghost" size="sm" class="group -ml-2.5 max-w-full font-normal">
        <ChevronRight class="text-muted-foreground transition-transform group-data-[state=open]:rotate-90" />
        <slot name="title">
          {{ title }}
        </slot>
      </Button>
    </CollapsibleTrigger>
    <CollapsibleContent class="pt-2">
      <slot />
    </CollapsibleContent>
  </Collapsible>
</template>

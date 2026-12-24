<script setup lang="ts">
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'

/** A card of divided setting rows (see SettingRow). */
defineProps<{ title?: string, description?: string }>()
</script>

<template>
  <Card class="gap-0 py-0">
    <CardHeader v-if="title || $slots.title" class="border-b py-5 [.border-b]:pb-5">
      <CardTitle class="flex flex-wrap items-center gap-2 text-base">
        <slot name="title">
          {{ title }}
        </slot>
      </CardTitle>
      <CardDescription v-if="description || $slots.description" class="max-w-prose leading-relaxed">
        <slot name="description">
          {{ description }}
        </slot>
      </CardDescription>
      <CardAction v-if="$slots.action">
        <slot name="action" />
      </CardAction>
    </CardHeader>
    <CardContent class="@container/settings divide-y px-0">
      <slot />
    </CardContent>
    <CardFooter v-if="$slots.footer" class="bg-muted/40 flex-wrap justify-end gap-2 border-t py-3.5 [.border-t]:pt-3.5">
      <slot name="footer" />
    </CardFooter>
  </Card>
</template>

<script setup lang="ts">
import type { PluginApproval } from '@/lib/types'
import { Badge } from '@/components/ui/badge'
import { APPROVAL_LABELS } from '@/lib/labels'

defineProps<{ approval: PluginApproval | string }>()

const CLASSES: Record<string, string> = {
  pending: 'border-warning/50 bg-warning/10 text-warning',
  approved: 'border-success/40 text-success',
  rejected: 'text-muted-foreground line-through decoration-muted-foreground/50',
}
</script>

<template>
  <Badge variant="outline" :class="CLASSES[approval]">
    <slot>{{ APPROVAL_LABELS[approval as PluginApproval] ?? approval }}</slot>
  </Badge>
</template>

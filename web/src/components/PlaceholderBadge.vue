<script setup lang="ts">
import { Badge } from '@/components/ui/badge'

defineProps<{ phase?: string }>()
</script>

<template>
  <Badge variant="outline" class="border-dashed border-warning/60 text-warning">
    占位<template v-if="phase">
      · {{ phase }}
    </template>
  </Badge>
</template>

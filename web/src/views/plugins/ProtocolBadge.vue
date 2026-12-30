<script setup lang="ts">
// phase9 §2: "自定义协议" vs "继承 OpenAI / Anthropic"; billing-only plugins show "计费插件".
import type { ProtocolSource } from '@/lib/pluginProtocol'
import { computed } from 'vue'
import { Badge } from '@/components/ui/badge'
import { protocolInfo } from '@/lib/pluginProtocol'

const props = defineProps<{ source: ProtocolSource | null | undefined }>()
const info = computed(() => protocolInfo(props.source))

const CLASSES: Record<string, string> = {
  custom: 'border-border bg-muted text-foreground',
  billing: 'border-action/50 bg-action/10 text-action',
}
</script>

<template>
  <span v-if="info.kind === 'unknown' && info.label === '—'" class="text-muted-foreground">—</span>
  <Badge v-else variant="outline" class="font-normal" :class="CLASSES[info.kind]" :title="info.description || undefined" :data-protocol="info.kind">
    {{ info.label }}
  </Badge>
</template>

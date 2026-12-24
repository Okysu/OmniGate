<script setup lang="ts">
import type { SettingSource } from '@/lib/types'
import { computed } from 'vue'
import { RotateCcw } from '@lucide/vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { SOURCE_DESCRIPTIONS, SOURCE_LABELS } from '@/lib/settingsForm'

/** A setting row with its value source badge and "恢复默认". */
const props = withDefaults(defineProps<{
  label: string
  for?: string
  source: SettingSource | null
  hint?: string
  error?: string | null
  layout?: 'row' | 'switch' | 'stacked'
  /** A reset request for this field is in flight. */
  resetting?: boolean
  /** Disable the reset action (e.g. while another save runs). */
  busy?: boolean
}>(), { for: undefined, hint: undefined, error: undefined, layout: 'row' })
defineEmits<{ reset: [] }>()

const SOURCE_CLASSES: Record<SettingSource, string> = {
  db: 'border-action/30 bg-action/10 text-action',
  env: 'border-amber-500/40 text-amber-700 dark:text-amber-400',
  default: 'text-muted-foreground',
}
const canReset = computed(() => props.source === 'db')
</script>

<template>
  <SettingRow :label="label" :for="$props.for" :error="error" :layout="layout">
    <template #badge>
      <Tooltip v-if="source">
        <TooltipTrigger as-child>
          <Badge variant="outline" class="h-4.5 px-1.5 text-[10px] font-normal" :class="SOURCE_CLASSES[source]" tabindex="0" data-testid="source-badge">
            {{ SOURCE_LABELS[source] }}
          </Badge>
        </TooltipTrigger>
        <TooltipContent class="max-w-64">
          {{ SOURCE_DESCRIPTIONS[source] }}
        </TooltipContent>
      </Tooltip>
      <Button
        v-if="canReset"
        type="button"
        variant="ghost"
        size="xs"
        class="text-muted-foreground -my-1"
        :disabled="resetting || busy"
        title="删除数据库中的值，恢复为环境变量或默认值"
        @click="$emit('reset')"
      >
        <Spinner v-if="resetting" />
        <RotateCcw v-else />
        恢复默认
      </Button>
    </template>
    <template v-if="hint || $slots.hint" #description>
      <slot name="hint">
        {{ hint }}
      </slot>
    </template>
    <slot />
  </SettingRow>
</template>

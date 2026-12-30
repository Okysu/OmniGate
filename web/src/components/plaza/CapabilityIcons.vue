<script setup lang="ts">
import type { Component } from 'vue'
import type { ModelCapabilities, ModelCapability } from '@/lib/types'
import { computed } from 'vue'
import { Binary, Brain, Eye, ImagePlus, ListOrdered, Mic, TextCursorInput, Volume2, Wrench } from '@lucide/vue'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { CAPABILITIES } from '@/lib/plaza'

/** Icons for the capabilities a model has, each with a tooltip. */
const props = withDefaults(defineProps<{ capabilities: ModelCapabilities, size?: 'sm' | 'md' }>(), { size: 'sm' })

const ICONS: Record<ModelCapability, Component> = { vision: Eye, tools: Wrench, reasoning: Brain, embedding: Binary, rerank: ListOrdered, imageGeneration: ImagePlus, audioInput: Mic, audioOutput: Volume2, completions: TextCursorInput }
const COLORS: Record<ModelCapability, string> = {
  vision: 'text-foreground bg-muted',
  tools: 'text-foreground bg-muted',
  reasoning: 'text-foreground bg-muted',
  rerank: 'text-foreground bg-muted',
  embedding: 'text-foreground bg-muted',
  imageGeneration: 'text-foreground bg-muted',
  audioInput: 'text-foreground bg-muted',
  audioOutput: 'text-foreground bg-muted',
  completions: 'text-foreground bg-muted',
}
const active = computed(() => CAPABILITIES.filter(c => props.capabilities[c.key]))
</script>

<template>
  <ul v-if="active.length" class="flex shrink-0 items-center gap-1" aria-label="模型能力">
    <li v-for="c in active" :key="c.key">
      <Tooltip>
        <TooltipTrigger as-child>
          <span
            class="relative z-10 flex items-center justify-center rounded-md"
            :class="[COLORS[c.key], size === 'md' ? 'size-7' : 'size-6']"
            tabindex="0"
            :aria-label="c.label"
            :data-capability="c.key"
          >
            <component :is="ICONS[c.key]" :class="size === 'md' ? 'size-4' : 'size-3.5'" aria-hidden="true" />
          </span>
        </TooltipTrigger>
        <TooltipContent>
          <p class="font-medium">
            {{ c.label }}
          </p>
          <p class="opacity-70">
            {{ c.description }}
          </p>
        </TooltipContent>
      </Tooltip>
    </li>
  </ul>
</template>

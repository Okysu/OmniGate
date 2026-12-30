<script setup lang="ts">
import { ColorAreaArea, ColorAreaRoot, ColorAreaThumb, ColorSliderRoot, ColorSliderThumb, ColorSliderTrack, isValidColor } from 'reka-ui'
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

/** `#rrggbb` colour: area and hue slider, or the hex value typed in. */
defineProps<{ label: string }>()
const color = defineModel<string>({ required: true })
const typed = ref(color.value)
watch(color, v => typed.value = v)

function set(v: string | undefined) {
  if (v && isValidColor(v))
    color.value = v.slice(0, 7).toLowerCase()
}
function commit() {
  const hex = typed.value.trim().replace(/^#?/, '#')
  if (/^#[0-9a-f]{6}$/i.test(hex))
    color.value = hex.toLowerCase()
  typed.value = color.value
}
</script>

<template>
  <Popover>
    <PopoverTrigger as-child>
      <Button type="button" variant="outline" class="w-full justify-start gap-2 px-2 font-mono text-xs font-normal" :aria-label="`${label} ${color}`">
        <span class="size-5 shrink-0 rounded-sm border" :style="{ background: color }" aria-hidden="true" />
        <span class="truncate">{{ color }}</span>
      </Button>
    </PopoverTrigger>
    <PopoverContent align="start" class="w-60 gap-3 p-3" @click.stop>
      <ColorAreaRoot v-slot="{ style }" :model-value="color" color-space="hsb" x-channel="saturation" y-channel="brightness" @update:model-value="set($event as string)">
        <ColorAreaArea class="relative h-36 w-full rounded-md" :style="style">
          <ColorAreaThumb class="focus-visible:ring-ring size-4 rounded-full border-2 border-white shadow outline-none focus-visible:ring-2" />
        </ColorAreaArea>
      </ColorAreaRoot>
      <ColorSliderRoot :model-value="color" color-space="hsb" channel="hue" class="relative flex h-4 w-full touch-none items-center" @update:model-value="set($event as string)">
        <ColorSliderTrack class="relative h-3 w-full rounded-full" />
        <ColorSliderThumb class="focus-visible:ring-ring block size-4 rounded-full border-2 border-white shadow outline-none focus-visible:ring-2" />
      </ColorSliderRoot>
      <Input v-model="typed" class="h-8 font-mono" maxlength="7" :aria-label="`${label}（十六进制）`" @change="commit" @keydown.enter.prevent="commit" />
    </PopoverContent>
  </Popover>
</template>

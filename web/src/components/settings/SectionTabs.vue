<script setup lang="ts" generic="T extends string">
import type { Component } from 'vue'
import { computed, useTemplateRef, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

export interface SectionTab<V extends string> {
  value: V
  label: string
  icon?: Component
  /** A dot next to the title: unsaved changes, or a field that needs fixing. */
  mark?: 'dirty' | 'error' | null
}

/**
 * Long forms split into sections: a side list on wide screens, a scrolling row on
 * small ones. Hidden sections stay mounted, so drafts and field errors survive.
 */
const props = withDefaults(defineProps<{ sections: SectionTab<T>[], side?: boolean, label?: string }>(), { side: true, label: '分组' })
const model = defineModel<T>({ required: true })

const wide = useMediaQuery('(min-width: 1024px)')
const vertical = computed(() => props.side && wide.value)

// Another section opens at its top, not at the previous one's scroll position.
// Runs within the flush, so a form that then scrolls to a field error wins.
const top = useTemplateRef<HTMLElement>('top')
watch(model, () => {
  const el = top.value
  let scroller = el?.parentElement
  while (scroller && !/auto|scroll/.test(getComputedStyle(scroller).overflowY))
    scroller = scroller.parentElement
  if (el && el.getBoundingClientRect().top < (scroller?.getBoundingClientRect().top ?? 0))
    el.scrollIntoView({ block: 'start' })
}, { flush: 'post' })
</script>

<template>
  <Tabs
    v-model="model"
    :orientation="vertical ? 'vertical' : 'horizontal'"
    class="min-w-0 gap-6"
    :class="vertical ? 'items-start gap-8' : ''"
  >
    <span ref="top" aria-hidden="true" class="absolute scroll-mt-[calc(var(--section-top,5rem)+1.5rem)]" />
    <div :class="vertical ? 'sticky top-(--section-top,5rem) w-48 shrink-0' : 'no-scrollbar -mx-1 max-w-full overflow-x-auto px-1'">
      <TabsList :aria-label="label" :class="vertical ? 'w-full items-stretch gap-1 bg-transparent p-0' : 'w-max'">
        <TabsTrigger
          v-for="s in sections"
          :key="s.value"
          :value="s.value"
          :class="vertical ? 'data-active:bg-action/10 data-active:text-action hover:bg-muted h-9 gap-2.5 px-3 group-data-[variant=default]/tabs-list:data-active:shadow-none dark:data-active:bg-action/15 dark:data-active:text-action dark:data-active:border-transparent' : 'px-3'"
        >
          <component :is="s.icon" v-if="s.icon" />
          {{ s.label }}
          <span
            v-if="s.mark"
            class="size-1.5 shrink-0 rounded-full"
            :class="[s.mark === 'error' ? 'bg-destructive' : 'bg-amber-500', vertical ? 'ml-auto' : '']"
          >
            <span class="sr-only">{{ s.mark === 'error' ? '（有错误）' : '（未保存）' }}</span>
          </span>
        </TabsTrigger>
      </TabsList>
    </div>
    <TabsContent
      v-for="s in sections"
      :key="s.value"
      :value="s.value"
      force-mount
      class="w-full min-w-0 space-y-6 data-[state=inactive]:hidden"
    >
      <slot :name="s.value" />
    </TabsContent>
  </Tabs>
</template>

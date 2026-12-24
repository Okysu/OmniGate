<script setup lang="ts">
import type { SettingsSection } from '@/lib/types'
import { Save, Undo2 } from '@lucide/vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'

/** A group of settings that is saved on its own. */
defineProps<{
  section: SettingsSection
  title: string
  description?: string
  dirty: boolean
  saving: boolean
  busy: boolean
  conflict: boolean
  error?: string
}>()
defineEmits<{ save: [], discard: [] }>()
</script>

<template>
  <SettingGroup :data-section="section" :description="description">
    <template #title>
      {{ title }}
      <Badge v-if="dirty" variant="outline" class="border-amber-500/40 text-amber-700 dark:text-amber-400">
        未保存
      </Badge>
    </template>
    <slot />
    <template #footer>
      <p v-if="error" class="text-destructive w-full text-xs" role="alert">
        {{ error }}
      </p>
      <div class="mr-auto">
        <slot name="actions" />
      </div>
      <Button type="button" variant="ghost" size="sm" :disabled="!dirty || busy" @click="$emit('discard')">
        <Undo2 />
        放弃修改
      </Button>
      <Button type="button" size="sm" :disabled="!dirty || busy || conflict" :data-testid="`save-${section}`" @click="$emit('save')">
        <Spinner v-if="saving" />
        <Save v-else />
        保存
      </Button>
    </template>
  </SettingGroup>
</template>

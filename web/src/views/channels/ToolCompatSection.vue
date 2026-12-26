<script setup lang="ts">
import type { ToolField, ToolOverrideRow } from '@/lib/toolCompat'
import type { ToolPolicy } from '@/lib/types'
import { computed } from 'vue'
import { Plus, Trash2 } from '@lucide/vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { TOOL_FIELDS } from '@/lib/toolCompat'

const props = defineProps<{
  /** Logical model names of the channel. */
  models: string[]
  errors: Record<string, string>
}>()
const policy = defineModel<ToolPolicy>('policy', { required: true })
const overrides = defineModel<ToolOverrideRow[]>('overrides', { required: true })

const INHERIT = 'inherit'
const fields = computed(() => policy.value.mode === 'off' ? TOOL_FIELDS.slice(0, 1) : TOOL_FIELDS)
const freeModels = computed(() => props.models.filter(m => !overrides.value.some(r => r.model === m)))

function setPolicy(key: ToolField, v: unknown) {
  policy.value = { ...policy.value, [key]: v }
}
function setRow(i: number, row: ToolOverrideRow) {
  overrides.value = overrides.value.map((r, n) => n === i ? row : r)
}
function setOverride(i: number, key: ToolField, v: unknown) {
  const row = overrides.value[i]!
  setRow(i, { ...row, policy: { ...row.policy, [key]: v === INHERIT ? undefined : v } })
}
</script>

<template>
  <SettingGroup title="工具兼容" description="Codex 等 Agent 会发送命名空间、自定义工具等专有格式。默认自动适配，一般不用修改。" data-testid="tool-compat">
    <SettingRow v-for="f in fields" :key="f.key" :label="f.label" :for="`ch-tool-${f.key}`" :description="f.description" :error="errors[`config.toolCompat.${f.key}`]">
      <Select :model-value="policy[f.key] ?? 'auto'" @update:model-value="v => setPolicy(f.key, v)">
        <SelectTrigger :id="`ch-tool-${f.key}`" class="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="o in f.options" :key="o.value" :value="o.value">
            {{ o.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </SettingRow>
    <SettingRow layout="stacked" label="按模型单独设置" description="同一渠道的模型能力不同时使用；没有单独设置的项目沿用上面的渠道设置。" :error="errors['config.toolCompat.models']">
      <div class="space-y-3">
        <div v-for="(row, i) in overrides" :key="i" class="space-y-3 rounded-md border p-3">
          <div class="flex gap-2">
            <Select :model-value="row.model" @update:model-value="v => setRow(i, { ...row, model: String(v) })">
              <SelectTrigger class="min-w-0 flex-1 font-mono text-xs" :aria-label="`第 ${i + 1} 项模型`">
                <SelectValue placeholder="选择模型" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="m in (row.model ? [row.model, ...freeModels] : freeModels)" :key="m" :value="m" class="font-mono text-xs">
                  {{ m }}{{ models.includes(m) ? '' : '（已不在模型映射中）' }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Button type="button" variant="ghost" size="icon" :aria-label="`删除第 ${i + 1} 项模型设置`" @click="overrides = overrides.filter((_, n) => n !== i)">
              <Trash2 />
            </Button>
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            <div v-for="f in TOOL_FIELDS" :key="f.key" class="space-y-1">
              <span class="text-muted-foreground text-xs">{{ f.label }}</span>
              <Select :model-value="row.policy[f.key] ?? INHERIT" @update:model-value="v => setOverride(i, f.key, v)">
                <SelectTrigger class="w-full text-xs" :aria-label="`${row.model || `第 ${i + 1} 项`}的${f.label}`">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="INHERIT">
                    沿用渠道设置
                  </SelectItem>
                  <SelectItem v-for="o in f.options" :key="o.value" :value="o.value">
                    {{ o.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
        <Button type="button" variant="outline" size="sm" :disabled="!freeModels.length" @click="overrides = [...overrides, { model: '', policy: {} }]">
          <Plus />
          添加模型
        </Button>
      </div>
    </SettingRow>
  </SettingGroup>
</template>

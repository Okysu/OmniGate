<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Plus, Trash2 } from '@lucide/vue'
import FormField from '@/components/FormField.vue'
import EmptyState from '@/components/EmptyState.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { controlLines } from '@/lib/control'

/** Categories are stored as `名称 | 判断问题 | 命中条件 | 非命中条件` lines, at most 32. */
const LIMIT = 32
const FIELDS = [
  { label: '判断问题', placeholder: '是否在索要可直接用于攻击的代码？', hint: '留空时用名称作为问题。' },
  { label: '命中条件', placeholder: '文本正在要求助手实施该行为', hint: '留空使用内置说明。' },
  { label: '非命中条件', placeholder: '新闻、教育或拒绝不算', hint: '留空使用内置说明。' },
]
interface Row { id: number, raw: string }

const model = defineModel<string[]>({ required: true })
const view = ref<'list' | 'text'>('list')
const opened = ref<string>()
let nextId = 0
const rows = ref<Row[]>([])
const lines = computed(() => rows.value.map(r => r.raw.trim()).filter(Boolean))
watch(model, (v) => {
  if (v.join('\n') !== lines.value.join('\n'))
    rows.value = v.map(raw => ({ id: nextId++, raw }))
}, { immediate: true, deep: true })

/** The last part keeps any extra `|`, as the server reads it. */
function parts(raw: string) {
  const p = raw.split('|').map(s => s.trim())
  return [p[0] ?? '', p[1] ?? '', p[2] ?? '', p.slice(3).join(' | ')]
}
function setPart(row: Row, index: number, value: string) {
  const p = parts(row.raw)
  p[index] = value.replace(/\n/g, ' ').replace(index < 3 ? /\|/g : /$^/, '')
  while (p.length > 1 && !p.at(-1)!.trim())
    p.pop()
  row.raw = p.join(' | ')
  model.value = lines.value
}
function add() {
  const row = { id: nextId++, raw: '新分类' }
  rows.value.push(row)
  opened.value = String(row.id)
  model.value = lines.value
}
function remove(id: number) {
  rows.value = rows.value.filter(r => r.id !== id)
  model.value = lines.value
}
</script>

<template>
  <SettingGroup title="审查分类" :description="`审核模型逐类判断请求。最多 ${LIMIT} 类，全部清空后不再审查。`">
    <template #action>
      <ToggleGroup :model-value="view" type="single" variant="outline" size="sm" aria-label="编辑方式" @update:model-value="v => { if (v) view = v as 'list' | 'text' }">
        <ToggleGroupItem value="list">
          逐项
        </ToggleGroupItem>
        <ToggleGroupItem value="text">
          文本
        </ToggleGroupItem>
      </ToggleGroup>
    </template>
    <div v-if="view === 'text'" class="px-6 py-5">
      <FormField label="分类文本" for="control-categories" hint="每行一类：名称 | 判断问题 | 命中条件 | 非命中条件。也可只写一句问题。">
        <Textarea id="control-categories" :model-value="model.join('\n')" rows="12" class="font-mono text-xs leading-relaxed" @update:model-value="v => (model = controlLines(String(v)))" />
      </FormField>
    </div>
    <template v-else>
      <EmptyState v-if="!rows.length" title="还没有审查分类" description="没有分类时，请求不会被审查。" />
      <Accordion v-else v-model="opened" type="single" collapsible>
        <AccordionItem v-for="row in rows" :key="row.id" :value="String(row.id)" class="px-6">
          <AccordionTrigger class="items-center gap-4 hover:no-underline">
            <span class="min-w-0 flex-1">
              <span class="block truncate font-medium">{{ parts(row.raw)[0] || '未命名' }}</span>
              <span v-if="parts(row.raw)[1]" class="text-muted-foreground mt-0.5 block truncate text-[13px] font-normal">{{ parts(row.raw)[1] }}</span>
            </span>
          </AccordionTrigger>
          <AccordionContent class="space-y-4 pb-5">
            <FormField label="名称" :for="`category-${row.id}`">
              <Input :id="`category-${row.id}`" :model-value="parts(row.raw)[0]" maxlength="80" @update:model-value="v => setPart(row, 0, String(v))" />
            </FormField>
            <FormField v-for="(f, i) in FIELDS" :key="f.label" :label="f.label" :for="`category-${row.id}-${i}`" :hint="f.hint">
              <Textarea :id="`category-${row.id}-${i}`" :model-value="parts(row.raw)[i + 1]" rows="2" :placeholder="f.placeholder" @update:model-value="v => setPart(row, i + 1, String(v))" />
            </FormField>
            <Button type="button" variant="ghost" size="sm" class="text-destructive hover:text-destructive" @click="remove(row.id)">
              <Trash2 />
              删除分类
            </Button>
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </template>
    <template v-if="view === 'list'" #footer>
      <span class="text-muted-foreground mr-auto text-xs tabular-nums">{{ rows.length }} / {{ LIMIT }} 类</span>
      <Button type="button" variant="outline" size="sm" :disabled="rows.length >= LIMIT" @click="add">
        <Plus />
        添加分类
      </Button>
    </template>
  </SettingGroup>
</template>

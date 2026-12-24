<script setup lang="ts">
import type { ControlProvider, ControlSettings, ProviderKind } from '@/lib/control'
import { computed, ref } from 'vue'
import { ChevronDown, CircleAlert, GitCompareArrows, Pencil, Plus, Trash2 } from '@lucide/vue'
import FormField from '@/components/FormField.vue'
import MultiSelect from '@/components/MultiSelect.vue'
import UnitInput from '@/components/UnitInput.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Item, ItemActions, ItemContent, ItemDescription, ItemTitle } from '@/components/ui/item'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { controlLines } from '@/lib/control'

const props = defineProps<{ models: { value: string, label: string }[] }>()
const config = defineModel<ControlSettings>({ required: true })
const secret = defineModel<string>('secret', { required: true })
const clear = defineModel<boolean>('clear', { required: true })

const LIMIT = 8
const names: Record<ProviderKind, string> = { jev: 'Jev', local: '本地规则', openai: 'OpenAI Moderation', llm: '平台模型' }
const notes: Partial<Record<ProviderKind, string>> = {
  local: '内置越狱、网络攻击、蒸馏、钓鱼信号。正则命中记为 1，不代表真实概率，不能与「自动封禁账号」规则搭配。',
  openai: '脱敏文本会发往 OpenAI 官方审核接口。它没有越狱、网络攻击或蒸馏分类，请另配主审。',
}
const labels = computed(() => config.value.categories.map(s => s.split('|')[0]!.trim()).filter(Boolean))
const uncovered = computed(() => labels.value.filter(l => !config.value.providers?.some(r => !r.shadow && r.labels.includes(l))))
const local = ['jailbreak', 'cyber attack', 'distillation', 'scam or phishing']
const openai = ['sexual content involving a minor', 'sexual content', 'violent or criminal assistance', 'harassment or hate', 'self-harm']
function supported(kind: ProviderKind) {
  const custom = config.value.localRules?.map(s => s.split('|')[0]!.trim()) ?? []
  return labels.value.filter(l => kind === 'openai' ? openai.includes(l) : kind !== 'local' || local.includes(l) || custom.includes(l))
}
function route(kind: ProviderKind, shadow: boolean): ControlProvider {
  return { kind, shadow, incremental: false, localGate: false, labels: supported(kind), threshold: kind === 'jev' ? config.value.threshold : 0.8, model: kind === 'llm' ? props.models.find(m => m.value === 'deepseek-flash')?.value ?? props.models[0]?.value : undefined, fallback: false, perThousand: 0 }
}
function pair() {
  const rows = config.value.providers ??= []
  const primary = rows.find(v => v.kind === 'jev' && !v.shadow && !v.incremental)
  const baseline = primary ?? route('jev', false)
  if (!primary) rows.push(baseline)
  rows.push({ ...baseline, labels: [...baseline.labels], incremental: true, shadow: true })
}
const paired = computed(() => config.value.providers?.some(v => v.kind === 'jev' && v.shadow && v.incremental))
const count = computed(() => config.value.providers?.length ?? 0)
const canPair = computed(() => !paired.value && count.value <= 6 && (!count.value || config.value.providers!.some(v => v.kind === 'jev' && !v.shadow && !v.incremental)))

function summary(row: ControlProvider) {
  return [
    row.kind === 'llm' && (row.model || '未选择模型'),
    `阈值 ${row.threshold}`,
    row.labels.length === labels.value.length ? '全部分类' : `${row.labels.length} 个分类`,
    row.incremental && '增量审核',
    row.localGate && '本地规则命中后调用',
    row.fallback && '失败时回退 Jev',
  ].filter(Boolean).join(' · ')
}

// ---------- editor: works on a copy, applied with 「完成」 ----------
const draft = ref<ControlProvider | null>(null)
const index = ref<number | null>(null)
const open = computed({ get: () => draft.value !== null, set: (v) => { if (!v) draft.value = null } })
function edit(i: number) {
  index.value = i
  draft.value = JSON.parse(JSON.stringify(config.value.providers![i])) as ControlProvider
}
function add() {
  index.value = null
  draft.value = route('local', true)
}
function apply() {
  if (!draft.value)
    return
  const rows = config.value.providers ??= []
  // The first provider added keeps Jev as the primary.
  if (!rows.length && index.value === null && (draft.value.shadow || draft.value.kind !== 'jev'))
    rows.push(route('jev', false))
  if (index.value === null)
    rows.push(draft.value)
  else
    rows[index.value] = draft.value
  draft.value = null
}
</script>

<template>
  <SettingGroup title="审核供应商" :description="count ? '任一主审命中即触发规则。影子只做异步对比，不参与处置。' : '目前由 Jev 初筛。添加供应商后默认保留 Jev 主审。'">
    <template #action>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button type="button" variant="outline" size="sm" :disabled="count >= LIMIT">
            <Plus />
            添加
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" class="w-52">
          <DropdownMenuItem @select="add">
            <Plus />
            添加供应商
          </DropdownMenuItem>
          <DropdownMenuItem :disabled="!canPair" @select="pair">
            <GitCompareArrows />
            对比 Jev 增量审核
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </template>
    <Item v-if="!count" class="rounded-none px-6 py-4">
      <ItemContent>
        <ItemTitle>Jev <Badge>主审</Badge></ItemTitle>
        <ItemDescription class="text-[13px]">
          默认 · 阈值 {{ config.threshold }} · 全部分类
        </ItemDescription>
      </ItemContent>
    </Item>
    <Item v-for="(row, i) in config.providers" :key="i" class="rounded-none px-6 py-4">
      <ItemContent class="min-w-0">
        <ItemTitle>
          {{ names[row.kind] }}
          <Badge :variant="row.shadow ? 'outline' : 'default'">
            {{ row.shadow ? '影子' : '主审' }}
          </Badge>
        </ItemTitle>
        <ItemDescription class="line-clamp-1 text-[13px]">
          {{ summary(row) }}
        </ItemDescription>
      </ItemContent>
      <ItemActions>
        <Button type="button" variant="ghost" size="icon-sm" :aria-label="`编辑供应商 ${i + 1}（${names[row.kind]}）`" @click="edit(i)">
          <Pencil />
        </Button>
        <Button type="button" variant="ghost" size="icon-sm" :aria-label="`移除供应商 ${i + 1}（${names[row.kind]}）`" @click="config.providers?.splice(i, 1)">
          <Trash2 />
        </Button>
      </ItemActions>
    </Item>
    <div v-if="count && uncovered.length" class="px-6 py-4">
      <Alert class="border-amber-500/40 bg-amber-500/5">
        <CircleAlert class="text-amber-600 dark:text-amber-400" />
        <AlertDescription>这些分类没有主审，不会触发处置：{{ uncovered.join('、') }}</AlertDescription>
      </Alert>
    </div>
  </SettingGroup>

  <SettingGroup v-if="count || config.openAIKeySet" title="供应商共用选项">
    <SettingRow label="OpenAI 官方 API Key" for="control-openai-key" :description="config.openAIKeySet ? '已加密保存，留空则保留。' : '仅使用 OpenAI Moderation 时需要。'">
      <div class="space-y-3">
        <Input id="control-openai-key" v-model="secret" :disabled="clear" type="password" autocomplete="new-password" :placeholder="config.openAIKeySet ? '••••••••' : 'sk-…'" />
        <label v-if="config.openAIKeySet" class="flex items-center gap-2 text-[13px]"><Switch v-model="clear" />保存时清除已有 Key</label>
      </div>
    </SettingRow>
    <SettingRow label="相同文本缓存" for="control-cache" description="0 表示关闭。只复用成功结果，每次匹配仍独立计数。">
      <UnitInput id="control-cache" v-model.number="config.cacheSeconds" type="number" min="0" max="3600" placeholder="0" suffix="秒" />
    </SettingRow>
    <SettingRow layout="stacked" label="附加本地规则" for="control-local-rules" description="每行填写：已定义的分类名 | Go 正则表达式。内置规则始终保留。">
      <Textarea id="control-local-rules" :model-value="config.localRules?.join('\n') ?? ''" rows="4" class="font-mono text-xs" placeholder="自定义分类 | 正则表达式" @change="(e: Event) => (config.localRules = controlLines((e.target as HTMLTextAreaElement).value))" />
    </SettingRow>
  </SettingGroup>

  <Sheet v-model:open="open">
    <SheetContent v-if="draft" class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-xl">
      <SheetHeader class="border-b">
        <SheetTitle>{{ index === null ? '添加供应商' : '编辑供应商' }}</SheetTitle>
        <SheetDescription>完成后还需点页面右上角的「保存配置」才会生效。</SheetDescription>
      </SheetHeader>
      <form id="control-provider-form" class="flex-1 space-y-5 overflow-y-auto p-6" @submit.prevent="apply">
        <FormField label="供应商" for="provider-kind" :hint="notes[draft.kind]">
          <Select :model-value="draft.kind" @update:model-value="v => draft && (draft = route(v as ProviderKind, draft.shadow))">
            <SelectTrigger id="provider-kind" class="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="(name, kind) in names" :key="kind" :value="kind">
                {{ name }}
              </SelectItem>
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="模式" :hint="draft.shadow ? '只做异步对比，不参与处置。' : '命中即触发规则。'">
          <ToggleGroup :model-value="draft.shadow ? 'shadow' : 'primary'" type="single" variant="outline" class="w-full" aria-label="模式" @update:model-value="v => { if (v && draft) { draft.shadow = v === 'shadow'; draft.fallback = false } }">
            <ToggleGroupItem value="primary" class="flex-1">
              主审
            </ToggleGroupItem>
            <ToggleGroupItem value="shadow" class="flex-1">
              影子
            </ToggleGroupItem>
          </ToggleGroup>
        </FormField>
        <FormField v-if="draft.kind === 'llm'" label="审核模型" for="provider-model">
          <Select v-model="draft.model">
            <SelectTrigger id="provider-model" class="w-full">
              <SelectValue placeholder="选择模型" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="m in models" :key="m.value" :value="m.value">
                {{ m.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </FormField>
        <FormField label="审核分类">
          <MultiSelect v-model="draft.labels" :options="supported(draft.kind).map(value => ({ value, label: value }))" placeholder="搜索分类" :max-visible-tags="6" />
        </FormField>
        <div class="grid gap-5 sm:grid-cols-2">
          <FormField label="命中阈值" for="provider-threshold">
            <Input id="provider-threshold" v-model.number="draft.threshold" type="number" min="0.01" max="1" step="0.01" />
          </FormField>
          <FormField v-if="draft.kind === 'llm' || draft.kind === 'jev'" label="每千次估算成本" for="provider-cost">
            <UnitInput id="provider-cost" v-model.number="draft.perThousand" type="number" min="0" step="0.01" suffix="元" />
          </FormField>
        </div>
        <SettingGroup v-if="draft.kind === 'jev' || draft.kind === 'llm' || !draft.shadow">
          <SettingRow v-if="draft.kind === 'jev'" layout="switch" label="增量审核" for="provider-incremental" description="固定提示词按账号和密钥隔离缓存，默认 300 秒，「相同文本缓存」大于 0 时沿用它。每 16 轮复查一次。影子对比会额外调用 Jev，建议先核对分歧再切换主审。">
            <Switch id="provider-incremental" v-model="draft.incremental" />
          </SettingRow>
          <SettingRow v-if="draft.kind === 'llm' || draft.kind === 'jev'" layout="switch" label="仅在本地规则命中后调用" for="provider-gate" description="所选分类都需要有本地规则。未匹配的请求会跳过此供应商，可能漏检，建议先用影子模式评估。">
            <Switch id="provider-gate" v-model="draft.localGate" />
          </SettingRow>
          <SettingRow v-if="!draft.shadow && draft.kind !== 'jev'" layout="switch" label="失败时回退 Jev" for="provider-fallback">
            <Switch id="provider-fallback" v-model="draft.fallback" />
          </SettingRow>
        </SettingGroup>
      </form>
      <SheetFooter class="border-t sm:flex-row sm:justify-end">
        <Button type="button" variant="outline" @click="open = false">
          取消
        </Button>
        <Button type="submit" form="control-provider-form">
          完成
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>
</template>

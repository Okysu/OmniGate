<script setup lang="ts">
import type { ControlProvider, ControlSettings, ProviderKind } from '@/lib/control'
import { computed } from 'vue'
import FormField from '@/components/FormField.vue'
import MultiSelect from '@/components/MultiSelect.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { controlLines } from '@/lib/control'

const props = defineProps<{ models: { value: string, label: string }[] }>()
const config = defineModel<ControlSettings>({ required: true })
const secret = defineModel<string>('secret', { required: true })
const clear = defineModel<boolean>('clear', { required: true })
const names = { jev: 'Jev', local: '本地规则', openai: 'OpenAI Moderation', llm: '平台模型' }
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
function add() {
  const rows = config.value.providers ??= []
  if (!rows.length) rows.push(route('jev', false))
  rows.push(route('local', true))
}
</script>

<template>
  <Card>
    <CardHeader class="flex-row items-center justify-between gap-2">
      <CardTitle>审核供应商</CardTitle>
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" :disabled="paired || (config.providers?.length ?? 0) > 6 || (!!config.providers?.length && !config.providers.some(v => v.kind === 'jev' && !v.shadow && !v.incremental))" @click="pair">
          对比 Jev 增量
        </Button>
        <Button variant="outline" :disabled="(config.providers?.length ?? 0) >= 8" @click="add">
          添加供应商
        </Button>
      </div>
    </CardHeader>
    <CardContent class="space-y-4">
      <p class="text-sm text-muted-foreground">
        {{ config.providers?.length ? '任一主审命中即可触发规则。影子仅异步对比，不参与处置。未分配给主审的分类不会触发处置。' : '沿用 Jev 初筛。添加后默认保留 Jev 主审，并以本地规则进行影子对比。' }}
      </p>
      <p v-if="config.providers?.length && uncovered.length" class="text-sm text-amber-700 dark:text-amber-400">
        未覆盖的分类 · {{ uncovered.join('、') }}
      </p>
      <div v-for="(row, i) in config.providers" :key="i" class="space-y-3 rounded-lg border p-4">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <FormField label="供应商">
            <Select :model-value="row.kind" @update:model-value="v => Object.assign(row, route(v as ProviderKind, row.shadow))">
              <SelectTrigger class="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="(name, kind) in names" :key="kind" :value="kind">
                  {{ name }}
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="模式">
            <Select :model-value="row.shadow ? 'shadow' : 'primary'" @update:model-value="v => { row.shadow = v === 'shadow'; row.fallback = false }">
              <SelectTrigger class="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="primary">
                  主审
                </SelectItem><SelectItem value="shadow">
                  影子
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="命中阈值">
            <Input v-model.number="row.threshold" type="number" min="0.01" max="1" step="0.01" />
          </FormField>
          <FormField v-if="row.kind === 'llm' || row.kind === 'jev'" label="每千次估算成本（元）">
            <Input v-model.number="row.perThousand" type="number" min="0" step="0.01" />
          </FormField>
          <FormField v-if="row.kind === 'llm'" label="审核模型">
            <Select v-model="row.model">
              <SelectTrigger class="w-full">
                <SelectValue placeholder="选择模型" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="m in models" :key="m.value" :value="m.value">
                  {{ m.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="审核分类" class="sm:col-span-2">
            <MultiSelect v-model="row.labels" :options="supported(row.kind).map(value => ({ value, label: value }))" placeholder="搜索分类" />
          </FormField>
        </div>
        <label v-if="row.kind === 'jev'" class="flex items-center gap-2 text-sm">
          <Switch v-model="row.incremental" />增量审核与固定提示词缓存
        </label>
        <p v-if="row.incremental" class="text-xs text-muted-foreground">
          固定提示词按账号和密钥隔离，默认缓存 300 秒，正数沿用下方缓存时长。每 16 轮复查。影子对比会额外调用 Jev，建议先核对分歧再切换主审。
        </p>
        <p v-if="row.kind === 'local'" class="text-xs text-muted-foreground">
          内置越狱、网络攻击、蒸馏、钓鱼信号。正则命中记为 1，不代表真实概率。禁止与直接封禁规则搭配。
        </p>
        <p v-if="row.kind === 'openai'" class="text-xs text-muted-foreground">
          脱敏文本会发往 OpenAI 官方审核接口。无越狱、网络攻击或蒸馏专用分类，请另配主审。
        </p>
        <label v-if="row.kind === 'llm' || row.kind === 'jev'" class="flex items-center gap-2 text-sm">
          <Switch v-model="row.localGate" />仅在本地规则命中后调用
        </label>
        <p v-if="row.localGate" class="text-xs text-muted-foreground">
          所选分类都需要本地规则。未匹配的请求将跳过此供应商，可能漏检，建议先在影子模式评估。
        </p>
        <div class="flex items-center justify-between">
          <label v-if="!row.shadow && row.kind !== 'jev'" class="flex items-center gap-2 text-sm"><Switch v-model="row.fallback" />失败时回退 Jev</label>
          <Button variant="ghost" class="ml-auto" size="sm" @click="config.providers?.splice(i, 1)">
            移除
          </Button>
        </div>
      </div>
      <div v-if="config.providers?.length || config.openAIKeySet" class="grid gap-4 sm:grid-cols-2">
        <FormField label="OpenAI 官方 API Key" :hint="config.openAIKeySet ? '已加密保存，留空保留。' : '仅使用 OpenAI 时需要。'">
          <Input v-model="secret" :disabled="clear" type="password" autocomplete="new-password" />
          <label v-if="config.openAIKeySet" class="flex items-center gap-2 text-xs"><Switch v-model="clear" />清除已保存的 Key</label>
        </FormField>
        <FormField label="相同审核文本缓存（秒）" hint="0 关闭整段缓存，最多 3600 秒。仅复用成功结果，每次匹配仍独立计数。">
          <Input v-model.number="config.cacheSeconds" type="number" min="0" max="3600" placeholder="0" />
        </FormField>
        <FormField label="附加本地规则" class="sm:col-span-2" hint="每行填写已定义的分类名 | Go 正则表达式。内置规则始终保留。">
          <Textarea :model-value="config.localRules?.join('\n') ?? ''" placeholder="自定义分类 | 正则表达式" @update:model-value="v => config.localRules = controlLines(String(v))" />
        </FormField>
      </div>
    </CardContent>
  </Card>
</template>

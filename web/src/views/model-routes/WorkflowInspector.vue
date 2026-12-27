<script setup lang="ts">
import type { Branch, Match, Workflow, WorkflowNode } from '@/lib/modelWorkflow'
import type { Price } from '@/lib/types'
import { ArrowDown, ArrowRight, ArrowUp, Plus, Trash2, X } from '@lucide/vue'
import { computed } from 'vue'
import FormField from '@/components/FormField.vue'
import UnitInput from '@/components/UnitInput.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useCurrency } from '@/composables/useCurrency'
import { defaultBranch, destinations, matches, nodeNames, protocols } from '@/lib/modelWorkflow'

const props = defineProps<{ graph: Workflow, models: string[], prices: Map<string, Price> }>()
const node = defineModel<WorkflowNode>({ required: true })
const emit = defineEmits<{ remove: [], select: [id: string] }>()
const { money } = useCurrency()
const targets = computed(() => destinations(props.graph, node.value.id))
const price = computed(() => props.prices.get(node.value.model ?? ''))
function move(index: number, delta: number) {
  const branches = node.value.branches
  const branch = branches?.[index]
  if (!branch || !branches) return
  branches.splice(index, 1)
  branches.splice(index + delta, 0, branch)
}
function setMatch(b: Branch, match: unknown) {
  if (typeof match !== 'string' || !Object.hasOwn(matches, match)) return
  delete b.value
  Object.assign(b, defaultBranch(match as Match, b.to))
}
function addBranch() {
  const list = node.value.branches
  if (!list) return
  const match = (Object.keys(matches) as Match[]).find(m => !list.some(b => b.match === m)) ?? 'contains'
  list.push(node.value.kind === 'classifier' ? { label: '', to: '' } : defaultBranch(match))
}
</script>

<template>
  <div class="flex items-center justify-between gap-2 border-b px-4 py-2.5">
    <div class="flex items-center gap-2 text-sm font-semibold">
      {{ nodeNames[node.kind] }}
      <Badge v-if="graph.entry === node.id" variant="secondary">
        入口
      </Badge>
    </div>
    <Button variant="ghost" size="icon-sm" :aria-label="'移除节点 ' + node.name" :disabled="graph.nodes.length <= 1" @click="emit('remove')">
      <Trash2 class="size-4" />
    </Button>
  </div>
  <div class="grid gap-4 p-4">
    <FormField label="节点名称" for="node-name">
      <Input id="node-name" v-model="node.name" maxlength="40" />
    </FormField>
    <template v-if="node.kind !== 'condition'">
      <FormField :label="node.kind === 'classifier' ? '判定模型' : '执行模型'" for="node-model">
        <Select v-model="node.model">
          <SelectTrigger id="node-model" class="w-full">
            <SelectValue placeholder="选择你可用的模型" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="m in models" :key="m" :value="m">
              {{ m }}
            </SelectItem>
          </SelectContent>
        </Select>
        <template #hint>
          <span v-if="price">
            每百万 Token 输入 {{ money(price.inputPerM) }} · 缓存读 {{ money(price.cacheReadPerM) }} · 输出 {{ money(price.outputPerM) }}
          </span>
          <span v-else-if="node.model">{{ models.includes(node.model) ? '暂无公开报价' : node.model + ' 已不可用，请重新选择' }}</span>
        </template>
      </FormField>
      <p v-if="node.kind === 'model'" class="text-muted-foreground text-xs leading-relaxed">
        这是当前路径的终点。发送原始请求，按此模型实际用量扣除套餐额度或钱包余额。
      </p>
    </template>
    <template v-if="node.branches">
      <div class="space-y-1">
        <h4 class="text-sm font-medium">
          {{ node.kind === 'classifier' ? '分类与去向' : '匹配顺序' }}
        </h4>
        <p class="text-muted-foreground text-xs leading-relaxed">
          {{ node.kind === 'classifier' ? '描述每类任务的判断标准和例子。模型会选择最符合的一项。' : '从上往下检查，命中第一项即跳转。条件判断免费。' }}
        </p>
      </div>
      <div v-for="(b, i) in node.branches" :key="i" class="grid min-w-0 gap-2">
        <div class="flex items-center gap-1">
          <span class="text-muted-foreground mr-auto text-xs">{{ node.kind === 'classifier' ? '分类' : '条件' }} {{ i + 1 }}</span>
          <Button variant="ghost" size="icon-xs" :aria-label="`上移分支 ${i + 1}`" :disabled="!i" @click="move(i, -1)">
            <ArrowUp />
          </Button>
          <Button variant="ghost" size="icon-xs" :aria-label="`下移分支 ${i + 1}`" :disabled="i === node.branches.length - 1" @click="move(i, 1)">
            <ArrowDown />
          </Button>
          <Button variant="ghost" size="icon-xs" :aria-label="`删除分支 ${i + 1}`" :disabled="node.branches.length === 1" @click="node.branches.splice(i, 1)">
            <X />
          </Button>
        </div>
        <Textarea v-if="node.kind === 'classifier'" v-model="b.label" class="min-h-14 text-sm" rows="2" maxlength="240" placeholder="例如，跨文件重构、架构设计" :aria-label="`分类 ${i + 1} 描述`" />
        <template v-else>
          <Select :model-value="b.match" @update:model-value="v => setMatch(b, v)">
            <SelectTrigger class="w-full" :aria-label="`条件 ${i + 1} 类型`">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="(label, key) in matches" :key="key" :value="key">
                {{ label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Select v-if="b.match === 'protocol'" v-model="b.value">
            <SelectTrigger class="w-full" aria-label="协议">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="(label, key) in protocols" :key="key" :value="key">
                {{ label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <UnitInput v-else-if="b.match === 'size'" type="number" suffix="KiB" :model-value="b.value" min="1" max="65536" aria-label="正文大小阈值" @update:model-value="v => b.value = String(v ?? '')" />
          <Input v-else-if="b.match === 'contains'" v-model="b.value" aria-label="匹配文字" placeholder="区分大小写，匹配前 2,048 字符" maxlength="128" />
        </template>
        <div class="flex min-w-0 items-center gap-2">
          <Button variant="ghost" size="icon-xs" :disabled="!b.to" :aria-label="`前往分支 ${i + 1} 的节点`" @click="emit('select', b.to)">
            <ArrowRight />
          </Button>
          <Select v-model="b.to">
            <SelectTrigger class="min-w-0 flex-1" :aria-label="`分支 ${i + 1} 去向`">
              <SelectValue placeholder="选择下一级" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="n in targets" :key="n.id" :value="n.id">
                {{ n.name }} · {{ nodeNames[n.kind] }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
      <Button variant="outline" size="sm" :disabled="node.branches.length >= 8" @click="addBranch">
        <Plus />添加分支
      </Button>
      <FormField label="默认分支" for="node-fallback" :hint="node.kind === 'classifier' ? '无文本、无匹配或返回格式无效时使用。上游报错、权限或额度不足会停止请求。' : '未匹配任何条件时使用。'">
        <Select v-model="node.fallback">
          <SelectTrigger id="node-fallback" class="w-full">
            <SelectValue placeholder="选择默认去向" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="n in targets" :key="n.id" :value="n.id">
              {{ n.name }} · {{ nodeNames[n.kind] }}
            </SelectItem>
          </SelectContent>
        </Select>
      </FormField>
    </template>
  </div>
</template>

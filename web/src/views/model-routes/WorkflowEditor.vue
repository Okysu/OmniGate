<script setup lang="ts">
import type { NodeKind, Port, Trial, Workflow } from '@/lib/modelWorkflow'
import type { Price } from '@/lib/types'
import { Bot, GitBranch, Info, Play, Sparkles, Workflow as WorkflowIcon } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'
import FormField from '@/components/FormField.vue'
import UnitInput from '@/components/UnitInput.vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { addNode, branchTitle, connect, nodeNames, removeNode, traceWorkflow, workflowStats } from '@/lib/modelWorkflow'
import WorkflowCanvas from './WorkflowCanvas.vue'
import WorkflowInspector from './WorkflowInspector.vue'

defineProps<{ models: string[], prices: Map<string, Price> }>()
const graph = defineModel<Workflow>({ required: true })
const selected = ref(graph.value.entry)
const pendingLink = ref<Port>()
const current = computed(() => graph.value.nodes.find(n => n.id === selected.value))
const stats = computed(() => workflowStats(graph.value))
const icons = { condition: GitBranch, classifier: Sparkles, model: Bot }
const tab = ref('edit')
const sample = reactive<Trial>({ text: '帮我分析这段代码的性能瓶颈', size: 16, protocol: 'openai.responses', tools: false, high: false, choices: new Map() })
const path = computed(() => traceWorkflow(graph.value, sample))
const result = computed(() => path.value.at(-1)?.node)
const classifiers = computed(() => path.value.filter(s => s.node.kind === 'classifier' && sample.text.trim()))
const hasJudge = computed(() => graph.value.nodes.some(n => n.kind === 'classifier'))
function add(kind: NodeKind) {
  const id = addNode(graph.value, kind, pendingLink.value)
  pendingLink.value = undefined
  if (id) selected.value = id
}
function remove() {
  removeNode(graph.value, selected.value)
  selected.value = graph.value.entry || graph.value.nodes[0]?.id || ''
}
function link(id: string, port: number, to: string) {
  connect(graph.value, id, port, to)
}
watch(() => graph.value.nodes, () => sample.choices.clear(), { deep: true })
</script>

<template>
  <div class="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
    <div class="min-w-0 space-y-3 lg:sticky lg:top-4">
      <Card class="gap-0 py-0">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2.5">
          <Tabs v-model="tab">
            <TabsList>
              <TabsTrigger value="edit">
                <WorkflowIcon />编排
              </TabsTrigger>
              <TabsTrigger value="test">
                <Play />试走
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <div v-if="tab === 'edit'" class="flex flex-wrap items-center gap-1">
            <Button v-for="(icon, kind) in icons" :key="kind" variant="outline" size="sm" class="text-xs" :aria-label="'添加' + nodeNames[kind]" :disabled="graph.nodes.length >= 16" @click="add(kind)">
              <component :is="icon" class="size-3.5" />{{ nodeNames[kind] }}
            </Button>
          </div>
          <p v-else class="text-muted-foreground text-xs">
            本地模拟 · 不发送请求，不扣费
          </p>
        </div>
        <WorkflowCanvas v-model:link="pendingLink" :graph="graph" :selected="selected" :trial="tab === 'test' ? path : undefined" @select="id => selected = id" @connect="link" />
      </Card>
      <div class="flex gap-2 text-xs leading-relaxed">
        <Info class="text-muted-foreground mt-0.5 size-4 shrink-0" />
        <div class="min-w-0 space-y-1">
          <p class="font-medium">
            {{ hasJudge ? `每次最多 ${stats.calls} 次 LLM 分类 + 1 次执行，按各自模型实际用量分别扣费。` : '条件判断免费，仅执行模型按实际用量扣费。' }}
          </p>
          <p v-if="hasJudge" class="text-muted-foreground">
            分类会将最新一条用户消息的前 2,048 个字符、协议、正文大小、工具和推理标记发给判定模型。执行失败时，已完成的分类仍计费。
          </p>
          <p class="text-muted-foreground">
            {{ graph.policy === 'sticky' ? '自动识别会话，无需配置请求头。命中后沿用执行模型，跳过所有判断。切换渠道或前缀变化仍可能丢失缓存。' : '每次请求重新判断，适合独立任务。反复切换模型可能增加缓存和判定费用。' }}
          </p>
        </div>
      </div>
    </div>
    <div class="min-w-0 space-y-3">
      <template v-if="tab === 'edit'">
        <Card class="grid grid-cols-2 gap-3 p-4">
          <FormField label="入口节点" for="flow-entry" class="min-w-0">
            <Select v-model="graph.entry">
              <SelectTrigger id="flow-entry" class="w-full">
                <SelectValue placeholder="选择入口" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="n in graph.nodes" :key="n.id" :value="n.id">
                  {{ n.name || n.id }}
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="会话策略" for="flow-policy" class="min-w-0">
            <Select v-model="graph.policy">
              <SelectTrigger id="flow-policy" class="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="sticky">
                  会话锁定
                </SelectItem>
                <SelectItem value="dynamic">
                  逐次判断
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
        </Card>
        <Card v-if="current" :key="current.id" class="gap-0 py-0">
          <WorkflowInspector :model-value="current" :graph="graph" :models="models" :prices="prices" @select="id => selected = id" @remove="remove" />
        </Card>
      </template>
      <Card v-else class="gap-4 p-4">
        <div>
          <h3 class="text-sm font-semibold">
            模拟一次新请求
          </h3>
          <p class="text-muted-foreground mt-1 text-xs leading-relaxed">
            按输入特征匹配本地条件。每到一个 LLM 节点，由你模拟它返回的分类。
          </p>
        </div>
        <FormField label="用户消息" for="sample-text">
          <Input id="sample-text" v-model="sample.text" maxlength="2048" />
        </FormField>
        <div class="grid grid-cols-2 gap-3">
          <FormField label="协议" for="sample-dialect" class="min-w-0">
            <Select v-model="sample.protocol">
              <SelectTrigger id="sample-dialect" class="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="openai.responses">
                  Responses
                </SelectItem>
                <SelectItem value="openai.chat">
                  Chat
                </SelectItem>
                <SelectItem value="anthropic.messages">
                  Messages
                </SelectItem>
              </SelectContent>
            </Select>
          </FormField>
          <FormField label="正文大小" for="sample-size">
            <UnitInput id="sample-size" v-model.number="sample.size" type="number" min="0" max="65536" suffix="KiB" />
          </FormField>
        </div>
        <div class="grid grid-cols-2">
          <Field orientation="horizontal">
            <Checkbox id="sample-high" v-model="sample.high" /><FieldLabel for="sample-high">
              高推理
            </FieldLabel>
          </Field>
          <Field orientation="horizontal">
            <Checkbox id="sample-tools" v-model="sample.tools" /><FieldLabel for="sample-tools">
              声明工具
            </FieldLabel>
          </Field>
        </div>
        <FormField v-for="{ node, port } in classifiers" :key="node.id" :label="node.name + ' · 模拟分类'" :for="'sample-' + node.id" class="min-w-0">
          <Select :model-value="String(port)" @update:model-value="v => sample.choices.set(node.id, Number(v))">
            <SelectTrigger :id="'sample-' + node.id" class="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="(b, i) in node.branches" :key="i" :value="String(i)" class="max-w-80 whitespace-normal">
                {{ branchTitle(b) }}
              </SelectItem>
              <SelectItem :value="String(node.branches?.length)">
                默认分支
              </SelectItem>
            </SelectContent>
          </Select>
        </FormField>
        <div class="grid gap-1 border-t pt-3 text-xs" aria-live="polite">
          <span class="text-muted-foreground">{{ path.map(s => s.node.name).join(' → ') }}</span>
          <strong class="font-mono text-sm break-all">{{ result?.kind === 'model' ? result.model || '待选模型' : '请连接到执行模型' }}</strong>
          <span v-if="result?.kind === 'model'">实际调用时会产生 {{ classifiers.length }} 次分类和 1 次执行。</span>
        </div>
      </Card>
    </div>
  </div>
</template>

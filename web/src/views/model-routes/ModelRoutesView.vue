<script setup lang="ts">
import type { ModelRoute, RouteMode, RouteSettings } from '@/lib/modelRoutes'
import type { Price } from '@/lib/types'
import { BookOpen, ChevronDown, CopyPlus, GitFork, Pencil, Plus, Trash2 } from '@lucide/vue'
import { computed, onMounted, ref } from 'vue'
import { toast } from 'vue-sonner'
import ChoiceCards from '@/components/ChoiceCards.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import CopyButton from '@/components/CopyButton.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import FormField from '@/components/FormField.vue'
import PageHeader from '@/components/PageHeader.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import UnitInput from '@/components/UnitInput.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Field, FieldDescription, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemTitle } from '@/components/ui/item'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { errorMessage, isVersionConflict } from '@/lib/api'
import { modelsApi } from '@/lib/endpoints'
import { conditions, modelRoutesApi, modes, presets, routeError, workflowTargets } from '@/lib/modelRoutes'
import RoutePreview from './RoutePreview.vue'
import WorkflowEditor from './WorkflowEditor.vue'
import { useRouteEditor } from './useRouteEditor'

const settings = ref<RouteSettings>()
const prices = ref(new Map<string, Price>())
const loading = ref(true)
const error = ref<unknown>()
const tab = ref('personal')
const platform = computed(() => tab.value === 'platform')
const models = computed(() => (platform.value ? settings.value?.platformModels : settings.value?.models) ?? [])
const routes = computed(() => (platform.value ? settings.value?.platform : settings.value?.personal)?.routes ?? [])
const templates = computed(() => [
  ...(platform.value ? [] : (settings.value?.platform.routes ?? []).filter(r => r.enabled).map(r => ({ source: '平台', r }))),
  ...presets(models.value).map(r => ({ source: '预设', r })),
])
const choices = (Object.keys(modes) as RouteMode[]).filter(value => value !== 'workflow').map(value => ({ value, title: modes[value].name, description: modes[value].summary }))
const saving = ref(false)
const { draft, opened, editing, targets, edit, setMode, setAlternate } = useRouteEditor(saving)
const removing = ref(false)
const toRemove = ref(-1)
const issue = computed(() => routeError(draft.value, models.value, routes.value.filter((_, i) => i !== editing.value)))
const paid = computed(() => draft.value.workflow?.nodes.some(n => n.kind === 'classifier'))
const example = computed(() => JSON.stringify({ model: routes.value.find(r => r.enabled)?.alias ?? 'auto', messages: [{ role: 'user', content: '你好' }] }, null, 2))

async function load() {
  loading.value = true
  error.value = null
  try {
    settings.value = await modelRoutesApi.list()
    if (!settings.value.platformModels) tab.value = 'personal'
  }
  catch (e) { error.value = e }
  finally { loading.value = false }
}
onMounted(() => {
  void load()
  void modelsApi.list().then(({ items }) => {
    for (const m of items) {
      if (m.price) prices.value.set(m.model, m.price)
    }
  }).catch(() => { /* The catalog is optional for private channels. */ })
})

async function persist(next: ModelRoute[]) {
  if (!settings.value || saving.value) return
  const scope = platform.value ? 'platform' : 'personal'
  saving.value = true
  try {
    settings.value[scope] = await modelRoutesApi.save(platform.value, { version: settings.value[scope].version, routes: next })
    opened.value = removing.value = false
    toast.success(scope === 'platform' ? '平台模板已更新' : '个人路由已更新')
  }
  catch (e) {
    if (isVersionConflict(e)) {
      opened.value = removing.value = false
      await load()
      toast.error('路由已在其他位置修改，已刷新列表，请重新编辑。')
    }
    else { toast.error(errorMessage(e)) }
  }
  finally { saving.value = false }
}
function save() {
  if (issue.value) return
  const next = [...routes.value]
  next[editing.value < 0 ? next.length : editing.value] = { ...draft.value }
  void persist(next)
}
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="模型路由" description="用一个名称调用多个模型。本地条件免费，LLM 分类和最终执行分别按实际用量计费。">
      <template #actions>
        <Button :disabled="!settings || saving || routes.length >= 32" @click="edit()">
          <Plus />{{ platform ? '新建模板' : '新建路由' }}
        </Button>
      </template>
    </PageHeader>
    <Skeleton v-if="loading" class="h-44" />
    <ErrorState v-else-if="error" :error="error" @retry="load" />
    <template v-else-if="settings">
      <Tabs v-if="settings.platformModels" v-model="tab">
        <TabsList>
          <TabsTrigger value="personal" :disabled="saving">
            我的路由
          </TabsTrigger>
          <TabsTrigger value="platform" :disabled="saving">
            平台模板
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <section class="space-y-3">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h2 class="font-semibold">
            {{ platform ? '公开模板' : '我的路由' }} <span class="text-muted-foreground ml-1 text-sm font-normal tabular-nums">{{ routes.length }} / 32</span>
          </h2>
          <p class="text-muted-foreground text-xs">
            {{ platform ? '启用后所有人可复制。修改不会影响已复制的个人路由。' : '仅当前账号可用。API Key 仍需允许目标模型和渠道。' }}
          </p>
        </div>
        <Card v-if="routes.length" class="py-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>名称</TableHead>
                <TableHead>策略与条件</TableHead>
                <TableHead>执行模型</TableHead>
                <TableHead>{{ platform ? '公开' : '启用' }}</TableHead>
                <TableHead class="text-right">
                  操作
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="(r, i) in routes" :key="r.alias">
                <TableCell class="py-3">
                  <div class="flex items-center gap-1">
                    <Button variant="link" size="sm" class="h-auto px-0 font-mono" :disabled="saving" @click="edit(r, i)">
                      {{ r.alias }}
                    </Button>
                    <CopyButton :value="r.alias" label="复制名称" size="icon-xs" />
                  </div>
                  <div class="text-muted-foreground max-w-56 truncate text-xs" :title="r.description">
                    {{ r.description }}
                  </div>
                </TableCell>
                <TableCell>
                  <div>{{ modes[r.mode].name }}</div>
                  <div class="text-muted-foreground mt-1 text-xs">
                    {{ conditions(r) }}
                  </div>
                </TableCell>
                <TableCell class="font-mono text-xs">
                  <div v-if="r.workflow" class="max-w-64 whitespace-normal">
                    {{ workflowTargets(r.workflow) }}
                  </div>
                  <div v-else>
                    {{ r.primary }}
                  </div>
                  <div v-if="r.advanced" class="text-muted-foreground mt-1">
                    {{ r.advanced }}
                  </div>
                </TableCell>
                <TableCell>
                  <Switch :model-value="r.enabled" :aria-label="`启用 ${r.alias}`" :disabled="saving" @update:model-value="v => persist(routes.map(x => x === r ? { ...x, enabled: v } : x))" />
                </TableCell>
                <TableCell>
                  <div class="flex items-center justify-end">
                    <Button variant="ghost" size="sm" :disabled="saving" @click="edit(r, i)">
                      <Pencil />编辑
                    </Button>
                    <Button variant="ghost" size="icon-sm" :aria-label="`删除 ${r.alias}`" :disabled="saving" @click="toRemove = i; removing = true">
                      <Trash2 />
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </Card>
        <EmptyState
          v-else :icon="GitFork" :title="platform ? '还没有平台模板' : '还没有个人路由'"
          :description="platform ? '从下方预设开始配置，启用后用户可以复制。' : '选一个模板，确认模型后保存即可在客户端使用。'"
          class="bg-card rounded-xl border border-dashed py-6"
        />
      </section>
      <section class="space-y-3">
        <h2 class="font-semibold">
          从模板开始
        </h2>
        <Card class="py-0">
          <ItemGroup class="gap-0">
            <Item v-for="{ source, r } in templates" :key="source + r.alias" role="listitem" class="border-border grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 rounded-none border-0 border-b last:border-b-0 sm:grid-cols-[minmax(9rem,1fr)_2fr_auto]">
              <ItemContent class="min-w-0">
                <ItemTitle class="max-w-full flex-wrap">
                  <code class="font-semibold break-all">{{ r.alias }}</code>
                  <Badge variant="secondary">
                    {{ source }}
                  </Badge>
                </ItemTitle>
                <ItemDescription class="text-xs">
                  {{ modes[r.mode].name }}
                </ItemDescription>
              </ItemContent>
              <ItemContent class="col-span-2 min-w-0 sm:col-span-1">
                <ItemDescription class="text-foreground line-clamp-none break-words">
                  {{ r.description || conditions(r) }}
                </ItemDescription>
                <ItemDescription v-if="r.workflow" class="line-clamp-none text-xs break-all">
                  {{ conditions(r) }} · {{ workflowTargets(r.workflow) }}
                </ItemDescription>
                <ItemDescription v-else class="line-clamp-none font-mono text-xs break-all">
                  {{ r.primary || '待选首选模型' }}
                  <template v-if="r.mode !== 'priority' || r.advanced">
                    · {{ r.advanced || (r.mode === 'priority' ? '待选备用模型' : '待选进阶模型') }}
                  </template>
                </ItemDescription>
              </ItemContent>
              <ItemActions class="col-start-2 row-start-1 sm:col-start-3">
                <Button variant="outline" size="sm" :disabled="saving || routes.length >= 32" @click="edit(r)">
                  <CopyPlus />{{ r.workflow ? '查看与编排' : '试算与使用' }}
                </Button>
              </ItemActions>
            </Item>
          </ItemGroup>
        </Card>
      </section>
      <Collapsible class="bg-card rounded-xl border text-sm">
        <CollapsibleTrigger as-child>
          <Button variant="ghost" class="h-11 w-full justify-start gap-2 rounded-xl px-4">
            <BookOpen /> 如何调用和保留缓存
            <ChevronDown class="text-muted-foreground ml-auto transition-transform group-aria-expanded/button:rotate-180" />
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent class="grid gap-5 border-t p-4 lg:grid-cols-2">
          <div class="min-w-0">
            <div class="mb-2 flex items-center justify-between">
              <code>POST /v1/chat/completions</code><CopyButton :value="example" />
            </div>
            <pre class="bg-muted overflow-auto rounded-lg p-3 text-xs">{{ example }}</pre>
          </div>
          <div class="text-muted-foreground space-y-2 text-sm leading-relaxed">
            <p>先保存并启用路由，再把客户端的 model 改成路由名称。支持 Chat Completions、Responses 和 Anthropic Messages。受限 Key 需放行工作流内所有判定和执行模型及其渠道。</p>
            <p>长对话推荐会话锁定。网关自动识别客户端的会话信息、Responses 续接 ID、缓存键或首轮消息。无需手动配置请求头，也可用 X-OmniGate-Session 指定会话。当前网关进程保留绑定 30 分钟，命中会顺延。</p>
            <p>分类和执行分别生成请求记录，各自按所选模型扣套餐或钱包。X-OmniGate-Decisions 给出判定请求 ID，X-OmniGate-Path 给出节点路径。</p>
            <p>切换模型、渠道或上游账号都可能使缓存失效。可在请求日志查看实际模型和缓存读量，或查看响应头 X-OmniGate-Model 和 X-OmniGate-Reason。</p>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </template>
    <Sheet :open="opened" @update:open="v => { if (!saving) opened = v }">
      <SheetContent class="gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[96vw]" :class="draft.workflow ? 'data-[side=right]:xl:max-w-[1380px]' : 'data-[side=right]:lg:max-w-5xl'" :show-close-button="!saving">
        <SheetHeader class="border-b">
          <SheetTitle>{{ editing < 0 ? '新建' : '编辑' }}{{ platform ? '平台模板' : '个人路由' }}</SheetTitle>
          <SheetDescription>{{ platform ? '模板仅使用平台可见模型，公开后可由用户复制。' : '仅当前账号使用。修改名称后，请同步更新客户端。' }}</SheetDescription>
        </SheetHeader>
        <div class="bg-muted/30 min-h-0 flex-1 overflow-y-auto" :inert="saving">
          <div class="flex flex-wrap items-center justify-between gap-3 px-4 pt-4 sm:px-6">
            <Tabs :model-value="draft.workflow ? 'workflow' : 'simple'" @update:model-value="v => setMode(v === 'workflow' ? 'workflow' : 'sticky')">
              <TabsList>
                <TabsTrigger value="workflow">
                  可视化工作流
                </TabsTrigger>
                <TabsTrigger value="simple">
                  简单规则
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <div class="flex items-center gap-2">
              <Switch id="route-enabled" v-model="draft.enabled" />
              <FieldLabel for="route-enabled">
                {{ platform ? '公开此模板' : '启用路由' }}
              </FieldLabel>
            </div>
          </div>
          <div class="grid items-start gap-4 p-4 sm:px-6" :class="!draft.workflow && 'lg:grid-cols-[minmax(0,1.22fr)_minmax(0,1fr)]'">
            <div class="min-w-0 space-y-5">
              <SettingGroup>
                <div class="grid gap-4" :class="draft.workflow ? 'px-4 py-3 sm:grid-cols-[minmax(10rem,1fr)_2fr]' : 'px-6 py-5'">
                  <FormField label="调用名称" for="alias" :hint="draft.workflow ? undefined : '填入客户端的 model 字段。支持小写字母、数字、点、横线和下划线。'">
                    <Input id="alias" v-model="draft.alias" class="font-mono" placeholder="fastmodel" maxlength="64" />
                  </FormField>
                  <FormField label="场景说明" for="route-description">
                    <Input id="route-description" v-model="draft.description" maxlength="160" placeholder="可选，描述适用场景" />
                  </FormField>
                </div>
                <SettingRow v-if="!draft.workflow" layout="stacked" label="选模方式">
                  <ChoiceCards :model-value="draft.mode" class="sm:grid-cols-2" label="选模方式" :options="choices" @update:model-value="setMode" />
                  <FieldDescription class="mt-3! text-xs leading-relaxed" aria-live="polite">
                    {{ modes[draft.mode].detail }}
                  </FieldDescription>
                </SettingRow>
              </SettingGroup>
              <SettingGroup v-if="!draft.workflow">
                <div class="grid gap-4 px-6 py-5" :class="targets.length === 2 && 'sm:grid-cols-2'">
                  <FormField v-for="k in targets" :key="k" :label="k === 'primary' ? '首选模型' : draft.mode === 'priority' ? '备用模型' : '进阶模型'" :for="k" class="min-w-0">
                    <Select v-model="draft[k]">
                      <SelectTrigger :id="k" class="w-full">
                        <SelectValue placeholder="选择实际模型" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="m in models" :key="m" :value="m">
                          {{ m }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </FormField>
                </div>
                <div v-if="draft.mode !== 'priority'" class="px-6 py-5">
                  <FieldSet class="min-w-0 gap-4">
                    <FieldLegend variant="label" class="mb-4">
                      满足任一条件时选用进阶模型
                    </FieldLegend>
                    <Field orientation="horizontal" class="gap-2.5">
                      <Checkbox id="route-high" v-model="draft.highReasoning" />
                      <FieldLabel for="route-high" class="font-normal">
                        高推理强度（high、xhigh、max、ultra）
                      </FieldLabel>
                    </Field>
                    <Field orientation="horizontal" class="gap-2.5">
                      <Checkbox id="route-tools" v-model="draft.tools" />
                      <FieldLabel for="route-tools" class="font-normal">
                        请求声明了工具，含客户端自动附带的工具
                      </FieldLabel>
                    </Field>
                    <Field class="gap-1.5">
                      <div class="flex flex-wrap items-center justify-between gap-2">
                        <FieldLabel for="route-threshold" class="font-normal">
                          正文至少
                        </FieldLabel>
                        <div class="w-32">
                          <UnitInput id="route-threshold" type="number" min="0" max="65536" step="1" suffix="KiB" :model-value="draft.thresholdKiB" @update:model-value="draft.thresholdKiB = Number($event)" />
                        </div>
                      </div>
                      <FieldDescription class="text-xs">
                        按完整 JSON 字节数计算，包含历史消息和附件。填 0 关闭大小条件。
                      </FieldDescription>
                    </Field>
                  </FieldSet>
                </div>
                <SettingRow layout="switch" label="不可用时允许切换" for="route-alternate" description="请求发出前，若目标没有可用渠道或 Key 受限，可尝试另一模型。切换可能增加费用或扣除钱包余额。余额或额度不足时不会自动切换。">
                  <Switch id="route-alternate" :model-value="draft.allowAlternate" @update:model-value="setAlternate" />
                </SettingRow>
              </SettingGroup>
            </div>
            <WorkflowEditor v-if="draft.workflow" v-model="draft.workflow" :models="models" :prices="prices" />
            <div v-else class="min-w-0 lg:sticky lg:top-5">
              <RoutePreview :route="draft" :prices="prices" />
              <p class="text-muted-foreground mt-3 text-xs leading-relaxed">
                会话绑定只在当前网关进程内有效。保持模型可以降低缓存丢失的概率，上游仍可能按未命中计费。
              </p>
            </div>
          </div>
        </div>
        <SheetFooter class="border-t sm:flex-row sm:items-center sm:justify-end">
          <p v-if="issue" class="text-muted-foreground mr-auto text-xs" role="status">
            {{ issue }}
          </p>
          <p v-else-if="paid" class="text-muted-foreground mr-auto text-xs leading-relaxed">
            {{ platform ? '用户启用副本后，' : '' }}判定模型会接收最多 2,048 字符的用户文本。<span class="text-foreground font-medium">分类和执行分别计费。</span>
          </p>
          <Button variant="outline" :disabled="saving" @click="opened = false">
            取消
          </Button>
          <Button :disabled="saving || !!issue" @click="save">
            {{ platform ? '保存模板' : '保存路由' }}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
    <ConfirmDialog v-model:open="removing" :loading="saving" :title="`删除 ${routes[toRemove]?.alias ?? ''}？`" :description="platform ? '已复制的个人路由不受影响。' : '使用此名称的客户端需要更换模型名。'" confirm-text="删除" destructive @confirm="persist(routes.filter((_, i) => i !== toRemove))" />
  </div>
</template>

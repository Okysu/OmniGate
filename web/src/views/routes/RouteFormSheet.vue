<script setup lang="ts">
import type { RouteFormState } from '@/lib/routeForm'
import type { Channel, Role, RouteRule } from '@/lib/types'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ArrowDown, ArrowUp, CircleAlert, Filter, Loader2, Plus, RefreshCw, Route, Trash2 } from '@lucide/vue'
import { FieldError } from '@/components/ui/field'
import ChoiceCards from '@/components/ChoiceCards.vue'
import UnitInput from '@/components/UnitInput.vue'
import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert'
import SettingRow from '@/components/settings/SettingRow.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
import { toast } from 'vue-sonner'
import MultiSelect from '@/components/MultiSelect.vue'
import RetryOnPicker from '@/components/RetryOnPicker.vue'
import SuggestInput from '@/components/SuggestInput.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { errorMessage, fieldErrors, isApiError, isVersionConflict } from '@/lib/api'
import { routesApi } from '@/lib/endpoints'
import { ROLE_LABELS, ROLES } from '@/lib/format'
import { CHANNEL_TYPE_LABELS, SCOPE_LABELS } from '@/lib/labels'
import {
  buildRoutePatch,
  buildRoutePayload,
  channelServedModels,
  emptyRouteForm,
  emptyTarget,
  formFromRule,
  isGlob,
  isInlineRouteErrorKey,
  listError,
  MAX_DESCRIPTION,
  MAX_FALLBACKS,
  MAX_NAME,
  MAX_TARGETS,
  matchesAny,
  moveItem,
  STRATEGIES,
  STRATEGY_DESCRIPTIONS,
  STRATEGY_LABELS,
  targetErrorKey,
  targetErrors,
  validateRouteForm,
} from '@/lib/routeForm'
import ModelPatternsField from './ModelPatternsField.vue'

const props = defineProps<{
  /** Rule being edited; null = create. */
  rule: RouteRule | null
  /** Prefilled form for "duplicate" (create mode only). */
  draft?: RouteFormState | null
  /** Channels the admin can manage (full views). */
  channels: Channel[]
  /** Current logical models (`/api/models?scope=all`). */
  models: string[]
  modelsLoading?: boolean
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [rule: RouteRule, created: boolean] }>()

const form = reactive<RouteFormState>(emptyRouteForm())
const errors = ref<Record<string, string>>({})
const formError = ref<string | null>(null)
const conflict = ref(false)
const saving = ref(false)
const reloading = ref(false)
const current = ref<RouteRule | null>(null)
const isEdit = computed(() => current.value !== null)

function reset(r: RouteRule | null, draft?: RouteFormState | null) {
  tab.value = 'match'
  current.value = r
  Object.assign(form, r ? formFromRule(r) : (draft ?? emptyRouteForm()))
  errors.value = {}
  formError.value = null
  conflict.value = false
}
watch(open, (v) => {
  if (v)
    reset(props.rule, props.draft)
})

// ---------- options ----------
const roleOptions = ROLES.map(r => ({ value: r, label: ROLE_LABELS[r] }))
const roles = computed<string[]>({
  get: () => form.roles,
  set: v => (form.roles = v.filter((x): x is Role => (ROLES as string[]).includes(x))),
})

const channelById = computed(() => new Map(props.channels.map(c => [c.id, c])))
const sortedChannels = computed(() => [...props.channels].sort((a, b) => b.priority - a.priority || a.name.localeCompare(b.name)))

function served(c: Channel): string[] {
  return channelServedModels(c, [...form.models, ...form.fallbackModels])
}
const servingChannels = computed(() => sortedChannels.value.filter(c => c.status === 'enabled' && served(c).length > 0))
const unusedServing = computed(() => servingChannels.value.filter(c => !form.targets.some(t => t.channelId === c.id)))

// ---------- targets ----------
function addTarget(channelId = '') {
  if (form.targets.length >= MAX_TARGETS)
    return
  form.targets.push(emptyTarget(channelId))
}
function addAllServing() {
  for (const c of unusedServing.value)
    addTarget(c.id)
}
function removeTarget(i: number) {
  form.targets.splice(i, 1)
  // Positional server keys no longer line up.
  errors.value = Object.fromEntries(Object.entries(errors.value).filter(([k]) => !targetErrorKey(k)))
}
function setTargetChannel(i: number, v: unknown) {
  const row = form.targets[i]
  if (row && typeof v === 'string')
    row.channelId = v
}
function takenElsewhere(channelId: string, i: number): boolean {
  return form.targets.some((t, j) => j !== i && t.channelId === channelId)
}

const overrideHint = computed(() => {
  switch (form.strategy) {
    case 'priority':
      return '优先级与权重都会生效：先按优先级分组，组内按权重随机。'
    case 'adaptive':
      return '权重覆盖值用作基础权重，网关按实际表现临时调整。'
    case 'weighted':
      return '「权重」策略忽略优先级，只有权重覆盖生效。'
    default:
      return `「${STRATEGY_LABELS[form.strategy]}」策略不使用优先级与权重排序；覆盖值仅在命中预览中显示。`
  }
})

// ---------- retry ----------
// ---------- fallbacks ----------
const fallbackDraft = ref('')
const fallbackSuggestions = computed(() => props.models.filter(m => !form.fallbackModels.includes(m) && !matchesAny(form.models, m)))
function addFallback() {
  const v = fallbackDraft.value.trim()
  if (!v || form.fallbackModels.includes(v) || form.fallbackModels.length >= MAX_FALLBACKS)
    return
  form.fallbackModels.push(v)
  fallbackDraft.value = ''
}
function moveFallback(i: number, d: number) {
  form.fallbackModels = moveItem(form.fallbackModels, i, i + d)
}
const fallbackMatchesRule = computed(() => form.fallbackModels.filter(m => !isGlob(m) && matchesAny(form.models, m)))

// ---------- strategy ----------

// ---------- errors ----------
const otherErrors = computed(() => Object.entries(errors.value).filter(([k]) => !isInlineRouteErrorKey(k, form.targets.length)))
const modelsError = computed(() => listError(errors.value, 'match.models'))
const rolesError = computed(() => listError(errors.value, 'match.roles'))
const fallbackError = computed(() => listError(errors.value, 'fallbackModels'))
const retryError = computed(() => errors.value['retry.retryOn'] ?? errors.value.retry)

type Tab = 'match' | 'targets' | 'retry'
const tab = ref<Tab>('match')
function tabOf(key: string): Tab {
  if (/^(?:strategy|targets|nativeFirst|preferTargets)/.test(key))
    return 'targets'
  return /^(?:retry|fallbackModels)/.test(key) ? 'retry' : 'match'
}
const tabs = computed<SectionTab<Tab>[]>(() => {
  const bad = new Set(Object.keys(errors.value).filter(k => isInlineRouteErrorKey(k, form.targets.length)).map(tabOf))
  const mark = (t: Tab) => (bad.has(t) ? 'error' as const : null)
  return [
    { value: 'match', label: '基本与匹配', icon: Filter, mark: mark('match') },
    { value: 'targets', label: '策略与渠道', icon: Route, mark: mark('targets') },
    { value: 'retry', label: '重试与回退', icon: RefreshCw, mark: mark('retry') },
  ]
})

function revealFirstError() {
  if (!tabs.value.find(t => t.value === tab.value)?.mark)
    tab.value = tabs.value.find(t => t.mark)?.value ?? tab.value
  void nextTick(() => {
    Array.from(document.querySelectorAll<HTMLElement>('#route-form [role=alert]'))
      .find(el => el.offsetParent !== null)
      ?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  })
}

async function submit() {
  formError.value = null
  errors.value = validateRouteForm(form)
  if (Object.keys(errors.value).length > 0) {
    formError.value = '请修正标记的字段后再保存'
    revealFirstError()
    return
  }
  saving.value = true
  try {
    const saved = current.value
      ? await routesApi.update(current.value.id, buildRoutePatch(form, current.value.version))
      : await routesApi.create(buildRoutePayload(form))
    toast.success(current.value ? '路由规则已保存' : '路由规则已创建')
    emit('saved', saved, !current.value)
    open.value = false
  }
  catch (err) {
    if (isVersionConflict(err)) {
      conflict.value = true
    }
    else if (isApiError(err) && err.status === 422) {
      errors.value = fieldErrors(err)
      formError.value = err.code === 'route_target_invalid' && Object.keys(errors.value).length === 0
        ? `${err.message}（目标渠道不存在或不提供匹配的模型）`
        : err.message
    }
    else {
      formError.value = errorMessage(err)
    }
    revealFirstError()
  }
  finally {
    saving.value = false
  }
}

async function reloadLatest() {
  if (!current.value)
    return
  reloading.value = true
  try {
    const id = current.value.id
    const latest = (await routesApi.list()).items.find(r => r.id === id)
    if (!latest) {
      formError.value = '该规则已被删除'
      return
    }
    reset(latest)
    toast.info('已加载最新数据，请重新修改后保存')
  }
  catch (err) {
    formError.value = errorMessage(err)
  }
  finally {
    reloading.value = false
  }
}
const strategyOptions = STRATEGIES.map(s => ({ value: s, title: STRATEGY_LABELS[s], description: STRATEGY_DESCRIPTIONS[s] }))
</script>

<template>
  <Sheet v-model:open="open">
    <SheetContent class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[90vw] data-[side=right]:lg:max-w-5xl" @interact-outside="(e: Event) => saving && e.preventDefault()">
      <SheetHeader class="border-b">
        <SheetTitle>{{ isEdit ? `编辑路由规则：${current?.name}` : '新建路由规则' }}</SheetTitle>
        <SheetDescription>
          规则命中后，按这里的策略、目标渠道、重试与回退设置为请求选择渠道。规则只会缩小候选范围，永远不会让用户使用本来无权使用的渠道。
        </SheetDescription>
      </SheetHeader>

      <form id="route-form" class="bg-muted/30 flex-1 space-y-6 overflow-y-auto p-4 [--section-top:0px] sm:p-6" novalidate @submit.prevent="submit">
        <Alert v-if="conflict" variant="destructive">
          <CircleAlert />
          <AlertTitle>该规则已被他人修改</AlertTitle>
          <AlertDescription>你的修改尚未保存。加载最新数据会丢弃当前表单中的修改。</AlertDescription>
          <AlertAction>
            <Button type="button" variant="outline" size="sm" :disabled="reloading" @click="reloadLatest">
              <RefreshCw :class="reloading ? 'animate-spin' : ''" />
              加载最新数据
            </Button>
          </AlertAction>
        </Alert>
        <Alert v-if="otherErrors.length" variant="destructive">
          <CircleAlert />
          <AlertDescription>
            <p v-for="[k, v] in otherErrors" :key="k">
              {{ k }}：{{ v }}
            </p>
          </AlertDescription>
        </Alert>

        <SectionTabs v-model="tab" :sections="tabs" label="路由规则分组">
          <template #match>
            <SettingGroup title="基本信息">
              <SettingRow label="名称" for="route-name" :error="errors.name">
                <Input id="route-name" v-model="form.name" :maxlength="MAX_NAME" required placeholder="例如：GPT 优先走低价渠道" :aria-invalid="!!errors.name" />
              </SettingRow>
              <SettingRow layout="switch" label="启用" for="route-enabled" description="停用的规则不参与匹配，请求继续向下匹配其他规则或使用默认路由。">
                <Switch id="route-enabled" v-model="form.enabled" />
              </SettingRow>
              <SettingRow layout="stacked" label="描述" for="route-desc" :error="errors.description" :description="`可选，最多 ${MAX_DESCRIPTION} 字。`">
                <Textarea id="route-desc" v-model="form.description" rows="2" :maxlength="MAX_DESCRIPTION" placeholder="规则的用途，方便其他管理员理解" :aria-invalid="!!errors.description" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="匹配条件" description="同时满足以下条件的请求使用本规则。">
              <SettingRow layout="stacked" label="模型" for="route-models" :error="modelsError" description="请求的逻辑模型名；支持 * 通配（gpt-* 匹配所有以 gpt- 开头的模型，* 匹配全部）。">
                <ModelPatternsField id="route-models" v-model="form.models" :models="models" :invalid="!!modelsError" />
              </SettingRow>
              <SettingRow label="用户角色" for="route-roles" :error="rolesError" description="只对这些角色的用户生效；不选表示所有角色。">
                <MultiSelect id="route-roles" v-model="roles" :options="roleOptions" empty-label="所有角色" placeholder="搜索角色" />
              </SettingRow>
              <SettingRow layout="switch" label="仅在指定时段生效" for="route-timed" description="时段结束后继续向下匹配路由规则。">
                <Switch id="route-timed" v-model="form.timed" />
              </SettingRow>
              <SettingRow v-if="form.timed" label="每日时段" for="route-start" :error="errors['match.daily']" description="支持跨午夜，按所填时区计算。">
                <div class="space-y-2">
                  <div class="flex items-center gap-2">
                    <Input id="route-start" v-model="form.start" type="time" aria-label="每日开始" />
                    <span class="text-muted-foreground text-sm">至</span>
                    <Input id="route-end" v-model="form.end" type="time" aria-label="每日结束" />
                  </div>
                  <Input id="route-zone" v-model="form.timezone" placeholder="Asia/Shanghai" aria-label="时区" />
                </div>
              </SettingRow>
            </SettingGroup>
          </template>

          <template #targets>
            <SettingGroup title="选路策略">
              <SettingRow layout="stacked" label="如何排序候选渠道" :error="errors.strategy">
                <ChoiceCards v-model="form.strategy" class="@xl/settings:grid-cols-2" label="选路策略" testid="strategy" :options="strategyOptions" />
              </SettingRow>
              <SettingRow layout="switch" label="优先原生协议" for="route-native" description="同一档候选中，优先选择与客户端协议相同、无需协议转换的渠道，减少转换损耗。关闭则完全按策略排序，不考虑协议。">
                <Switch id="route-native" v-model="form.nativeFirst" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup description="留空时使用全部可用平台渠道。指定渠道后，默认只在所选范围内路由。所选平台渠道提供某个回退模型时，该模型沿用本规则的渠道设置，其他回退模型按自身路由匹配。自有和共享渠道优先，所有尝试均受 Key 权限约束。">
              <template #title>
                目标渠道
                <Badge variant="secondary" class="tabular-nums">
                  {{ form.targets.length }} / {{ MAX_TARGETS }}
                </Badge>
              </template>
              <SettingRow v-if="form.targets.length" layout="switch" label="允许回退到其他可用平台渠道" for="route-prefer-targets" description="优先使用所选渠道，都不可用时再使用其他渠道。">
                <Switch id="route-prefer-targets" v-model="form.preferTargets" />
              </SettingRow>
              <div class="space-y-3 px-6 py-5">
                <FieldError v-if="errors.targets">
                  {{ errors.targets }}
                </FieldError>
                <p v-if="!form.targets.length && channels.length" class="text-muted-foreground text-sm">
                  未指定，使用全部可用平台渠道。
                </p>
                <div v-if="form.targets.length" class="space-y-2">
                  <div class="text-muted-foreground hidden grid-cols-[minmax(0,1fr)_9rem_9rem_auto] gap-2 text-xs md:grid">
                    <span>渠道</span><span>优先级覆盖</span><span>权重覆盖</span><span class="w-8" />
                  </div>
                  <div v-for="(t, i) in form.targets" :key="t.uid" class="grid gap-2 rounded-lg border p-2 md:grid-cols-[minmax(0,1fr)_9rem_9rem_auto] md:border-0 md:p-0" :data-target-index="i">
                    <div class="min-w-0 space-y-1">
                      <Select :model-value="t.channelId || undefined" @update:model-value="(v) => setTargetChannel(i, v)">
                        <SelectTrigger class="w-full" :aria-label="`第 ${i + 1} 个目标渠道`" :aria-invalid="!!targetErrors(errors, i).channelId">
                          <SelectValue placeholder="选择渠道">
                            <span v-if="t.channelId" class="truncate">{{ channelById.get(t.channelId)?.name ?? t.channelId }}</span>
                            <span v-else class="text-muted-foreground">选择渠道</span>
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem v-for="c in sortedChannels" :key="c.id" :value="c.id" :disabled="takenElsewhere(c.id, i)">
                            <span class="truncate">{{ c.name }}</span>
                            <span class="text-muted-foreground ml-2 text-xs">{{ CHANNEL_TYPE_LABELS[c.type] ?? c.type }} · {{ c.status === 'enabled' ? `优先级 ${c.priority} / 权重 ${c.weight}` : '已停用' }}</span>
                          </SelectItem>
                        </SelectContent>
                      </Select>
                      <p v-if="targetErrors(errors, i).channelId" class="text-destructive text-xs" role="alert">
                        {{ targetErrors(errors, i).channelId }}
                      </p>
                      <template v-else-if="t.channelId">
                        <p v-if="channelById.get(t.channelId)" class="flex flex-wrap items-center gap-1.5 text-xs">
                          <Badge variant="outline" class="h-4 px-1 text-[10px]">
                            {{ CHANNEL_TYPE_LABELS[channelById.get(t.channelId)!.type] ?? channelById.get(t.channelId)!.type }}
                          </Badge>
                          <Badge variant="outline" class="h-4 px-1 text-[10px]">
                            {{ SCOPE_LABELS[channelById.get(t.channelId)!.scope] }}
                          </Badge>
                          <Badge v-if="channelById.get(t.channelId)!.status !== 'enabled'" variant="secondary" class="h-4 px-1 text-[10px]">
                            已停用
                          </Badge>
                          <span v-if="!form.models.length" class="text-muted-foreground">先填写匹配模型</span>
                          <span v-else-if="served(channelById.get(t.channelId)!).length" class="text-emerald-700 dark:text-emerald-400">
                            提供 {{ served(channelById.get(t.channelId)!).length }} 个匹配模型
                          </span>
                          <span v-else class="text-amber-700 dark:text-amber-400">不提供任何匹配的模型，将被跳过</span>
                        </p>
                        <p v-else class="text-xs text-amber-700 dark:text-amber-400">
                          渠道不存在或你无权管理（{{ t.channelId }}）
                        </p>
                      </template>
                      <p v-if="targetErrors(errors, i)['']" class="text-destructive text-xs" role="alert">
                        {{ targetErrors(errors, i)[''] }}
                      </p>
                    </div>
                    <div class="space-y-1">
                      <Label :for="`target-pri-${t.uid}`" class="text-muted-foreground text-xs md:sr-only">优先级覆盖</Label>
                      <Input
                        :id="`target-pri-${t.uid}`"
                        v-model="t.priority"
                        inputmode="numeric"
                        :placeholder="channelById.get(t.channelId) ? `沿用渠道设置（${channelById.get(t.channelId)!.priority}）` : '沿用渠道设置'"
                        class="text-xs tabular-nums"
                        :aria-invalid="!!targetErrors(errors, i).priority"
                      />
                      <p v-if="targetErrors(errors, i).priority" class="text-destructive text-xs" role="alert">
                        {{ targetErrors(errors, i).priority }}
                      </p>
                    </div>
                    <div class="space-y-1">
                      <Label :for="`target-weight-${t.uid}`" class="text-muted-foreground text-xs md:sr-only">权重覆盖</Label>
                      <Input
                        :id="`target-weight-${t.uid}`"
                        v-model="t.weight"
                        inputmode="numeric"
                        :placeholder="channelById.get(t.channelId) ? `沿用渠道设置（${channelById.get(t.channelId)!.weight}）` : '沿用渠道设置'"
                        class="text-xs tabular-nums"
                        :aria-invalid="!!targetErrors(errors, i).weight"
                      />
                      <p v-if="targetErrors(errors, i).weight" class="text-destructive text-xs" role="alert">
                        {{ targetErrors(errors, i).weight }}
                      </p>
                    </div>
                    <Button type="button" variant="ghost" size="icon" class="justify-self-end" :aria-label="`移除第 ${i + 1} 个目标渠道`" @click="removeTarget(i)">
                      <Trash2 />
                    </Button>
                  </div>
                  <p class="text-muted-foreground text-xs">
                    覆盖值留空表示沿用渠道设置（权重 1–1000；优先级为整数，越大越优先）。{{ overrideHint }}
                  </p>
                </div>
                <p v-if="!channels.length" class="text-muted-foreground text-xs">
                  没有你可以管理的渠道。
                </p>
              </div>
              <template #footer>
                <Button v-if="unusedServing.length && form.models.length" type="button" variant="ghost" size="sm" class="mr-auto" @click="addAllServing">
                  <Plus />
                  添加提供主模型或回退模型的渠道（{{ unusedServing.length }}）
                </Button>
                <Button type="button" variant="outline" size="sm" :disabled="form.targets.length >= MAX_TARGETS || !channels.length" @click="addTarget()">
                  <Plus />
                  添加目标渠道
                </Button>
              </template>
            </SettingGroup>
          </template>

          <template #retry>
            <SettingGroup title="重试">
              <SettingRow label="最多尝试次数" for="route-attempts" :error="errors['retry.maxAttempts']" description="1–5，含首次请求。每次失败后换下一个候选渠道重试。">
                <UnitInput id="route-attempts" v-model="form.maxAttempts" type="number" min="1" max="5" step="1" suffix="次" :aria-invalid="!!errors['retry.maxAttempts']" />
              </SettingRow>
              <SettingRow layout="stacked" label="可以换渠道重试的失败" :error="retryError" description="未勾选的失败类型直接返回给客户端，不再尝试其他渠道。全部不勾选 = 不重试。">
                <RetryOnPicker v-model="form.retryOn" id-prefix="route-retry" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="回退模型">
              <SettingRow layout="stacked" :label="`按顺序尝试，最多 ${MAX_FALLBACKS} 个`" for="route-fallback" :error="fallbackError">
                <template #description>
                  请求模型没有可用渠道，或尝试后满足重试条件时，依次尝试回退模型。所选渠道可只提供回退模型。
                  <strong class="text-foreground">按实际提供服务的模型计价</strong>并计入套餐配额，请求日志会标注「回退 → 模型」。
                </template>
                <div class="space-y-3">
                  <ol v-if="form.fallbackModels.length" class="space-y-1.5">
                    <li v-for="(m, i) in form.fallbackModels" :key="m" class="flex items-center gap-2 rounded-md border px-2 py-1">
                      <span class="text-muted-foreground w-4 text-xs tabular-nums">{{ i + 1 }}</span>
                      <span class="min-w-0 flex-1 truncate font-mono text-xs">{{ m }}</span>
                      <Button type="button" variant="ghost" size="icon-sm" :disabled="i === 0" :aria-label="`上移 ${m}`" @click="moveFallback(i, -1)">
                        <ArrowUp />
                      </Button>
                      <Button type="button" variant="ghost" size="icon-sm" :disabled="i === form.fallbackModels.length - 1" :aria-label="`下移 ${m}`" @click="moveFallback(i, 1)">
                        <ArrowDown />
                      </Button>
                      <Button type="button" variant="ghost" size="icon-sm" :aria-label="`移除 ${m}`" @click="form.fallbackModels.splice(i, 1)">
                        <Trash2 />
                      </Button>
                    </li>
                  </ol>
                  <div class="flex gap-2">
                    <SuggestInput
                      id="route-fallback"
                      v-model="fallbackDraft"
                      :options="fallbackSuggestions"
                      :exclude="form.fallbackModels"
                      placeholder="模型名，回车添加"
                      mono
                      class="flex-1"
                      :disabled="form.fallbackModels.length >= MAX_FALLBACKS"
                      :invalid="!!fallbackError"
                      @select="addFallback"
                      @enter="(e) => { e.preventDefault(); addFallback() }"
                    />
                    <Button type="button" variant="outline" :disabled="!fallbackDraft.trim() || form.fallbackModels.length >= MAX_FALLBACKS" @click="addFallback">
                      <Plus />
                      添加
                    </Button>
                  </div>
                  <p v-if="fallbackMatchesRule.length" class="text-xs text-amber-700 dark:text-amber-400">
                    {{ fallbackMatchesRule.join('、') }} 也匹配本规则，回退时会再次使用本规则的渠道设置。
                  </p>
                </div>
              </SettingRow>
            </SettingGroup>
          </template>
        </SectionTabs>
      </form>

      <SheetFooter class="border-t sm:flex-row sm:items-center sm:justify-end">
        <p v-if="formError" class="text-destructive mr-auto text-xs" role="alert">
          {{ formError }}
        </p>
        <Button type="button" variant="outline" :disabled="saving" @click="open = false">
          取消
        </Button>
        <Button type="submit" form="route-form" :disabled="saving || conflict">
          <Loader2 v-if="saving" class="animate-spin" />
          {{ isEdit ? '保存' : '创建' }}
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>
</template>

<script setup lang="ts">
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
import type { ChannelFormState } from '@/lib/channelForm'
import type { PluginFormState } from './pluginForm'
import type { AnthropicAuthHeader, Channel, ChannelScope, ChannelType, MaxTokensField, PluginManifest } from '@/lib/types'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { Boxes, CircleAlert, Download, KeyRound, Loader2, Plus, RefreshCw, Route, Settings2, Share2, SlidersHorizontal, Trash2 } from '@lucide/vue'
import { toast } from 'vue-sonner'
import SharePicker from '@/components/SharePicker.vue'
import UnitInput from '@/components/UnitInput.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { api, errorMessage, fieldErrors, isApiError, isVersionConflict } from '@/lib/api'
import { balanceThresholdError, buildChannelPayload, emptyChannelForm, formFromChannel, hasBalanceOutput, normalizeSharedWith } from '@/lib/channelForm'
import { channelsApi } from '@/lib/endpoints'
import { CHANNEL_BASE_URL_HINTS, CHANNEL_TYPE_LABELS, manifestChannelType, SCOPE_DESCRIPTIONS, SCOPE_LABELS } from '@/lib/labels'
import { addedGroups, GROUP_SHARE_ADMIN_ONLY } from '@/lib/shares'
import { isFullChannel } from '@/lib/types'
import { useAuthStore } from '@/stores/auth'
import DiscoverModelsDialog from './DiscoverModelsDialog.vue'
import { emptyPluginForm, pluginPayload, validatePluginForm } from './pluginForm'
import PluginSection from './PluginSection.vue'
import ToolCompatSection from './ToolCompatSection.vue'

const props = defineProps<{
  /** Channel being edited; null = create. */
  channel: Channel | null
  canManage: boolean
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [channel: Channel, created: boolean] }>()

const form = reactive<ChannelFormState>(emptyChannelForm())
const errors = ref<Record<string, string>>({})
const formError = ref<string | null>(null)
const conflict = ref(false)
const saving = ref(false)
const reloading = ref(false)
/** Latest server copy (refreshed after a conflict reload). */
const current = ref<Channel | null>(null)

const auth = useAuthStore()
const edgeNodes = ref<string[]>([])
const edgeFailed = ref(false)
const ownPrivate = computed(() => form.scope === 'private' && (!current.value || current.value.owner.id === auth.user?.id))
watch(() => open.value && ownPrivate.value ? current.value?.id || 'new' : '', async (id, _, onCleanup) => {
  edgeNodes.value = []
  edgeFailed.value = false
  if (!id)
    return
  const ctrl = new AbortController()
  onCleanup(() => ctrl.abort())
  try {
    const result = await api.get<{ items: string[] }>('/api/personal-edge-options', {
      query: id === 'new' ? {} : { channelId: id },
      signal: ctrl.signal,
    })
    if (!ctrl.signal.aborted)
      edgeNodes.value = result.items
  }
  catch {
    if (!ctrl.signal.aborted)
      edgeFailed.value = true
  }
})
const isEdit = computed(() => current.value !== null)

// ---------- sections ----------
type Tab = 'basic' | 'models' | 'routing' | 'advanced' | 'sharing'
const tab = ref<Tab>('basic')
function tabOf(key: string): Tab | null {
  if (key === 'models')
    return 'models'
  if (['priority', 'weight', 'alerts', 'alerts.balanceBelow'].includes(key))
    return 'routing'
  if (['config.headers', 'config.timeoutSeconds', 'config.maxTokensField', 'config.authHeader'].includes(key) || key.startsWith('config.toolCompat'))
    return 'advanced'
  if (key === 'scope' || key.startsWith('sharedWith'))
    return 'sharing'
  if (['name', 'type', 'baseUrl', 'status', 'apiKey', 'pluginVersionId'].includes(key) || /^(?:pluginConfig|secrets)\./.test(key))
    return 'basic'
  return null
}
const tabs = computed<SectionTab<Tab>[]>(() => {
  const bad = new Set(Object.keys(errors.value).map(tabOf))
  const mark = (t: Tab) => (bad.has(t) ? 'error' as const : null)
  return [
    { value: 'basic', label: '基本与凭据', icon: Settings2, mark: mark('basic') },
    { value: 'models', label: '模型映射', icon: Boxes, mark: mark('models') },
    { value: 'routing', label: '路由与告警', icon: Route, mark: mark('routing') },
    { value: 'advanced', label: '高级', icon: SlidersHorizontal, mark: mark('advanced') },
    { value: 'sharing', label: '共享', icon: Share2, mark: mark('sharing') },
  ]
})

// ---------- plugin ----------
const pluginState = ref<PluginFormState>(emptyPluginForm())
/** Remounts the plugin section (fresh load) on every open / reload. */
const pluginKey = ref(0)
/** Values last prefilled from manifest.defaults (create), to avoid clobbering user edits. */
let prefilledBaseUrl = ''
let prefilledModels = ''

function reset(c: Channel | null) {
  tab.value = 'basic'
  current.value = c
  Object.assign(form, c ? formFromChannel(c) : emptyChannelForm())
  errors.value = {}
  formError.value = null
  conflict.value = false
  pluginState.value = emptyPluginForm()
  pluginKey.value++
  prefilledBaseUrl = ''
  prefilledModels = ''
}

const modelGridClass = computed(() => form.type === 'openai' ? 'grid-cols-[1fr_1fr_10rem_auto]' : 'grid-cols-[1fr_1fr_auto]')

function modelsKey(rows: ChannelFormState['models']): string {
  return JSON.stringify(rows.filter(m => m.model.trim() || m.upstreamModel.trim()).map(m => [m.model.trim(), m.upstreamModel.trim(), m.upstreamProtocol ?? 'chat']))
}

/** Create: lock the type to the plugin's protocol and prefill manifest.defaults. */
function onPluginManifest(m: PluginManifest) {
  const t = manifestChannelType(m)
  if (t)
    form.type = t
  if (isEdit.value)
    return
  const base = m.defaults.baseUrl ?? ''
  if (form.baseUrl.trim() === '' || form.baseUrl === prefilledBaseUrl) {
    form.baseUrl = base
    prefilledBaseUrl = base
  }
  const defaults = (m.defaults.models ?? []).map(d => ({ model: d.model, upstreamModel: d.upstreamModel || d.model }))
  const currentKey = modelsKey(form.models)
  if (currentKey === '[]' || currentKey === prefilledModels) {
    form.models = defaults.length ? defaults : [{ model: '', upstreamModel: '' }]
    prefilledModels = modelsKey(form.models)
  }
}

/**
 * Whether the selected plugin version has a capability whose output kind is
 * `balance` (e.g. DeepSeek's `balance.get`) — the backend raises upstream
 * balance alerts from those results (null = unknown / no plugin yet).
 */
const hasBalanceCapability = computed<boolean | null>(() => {
  const m = pluginState.value.manifest
  if (!m)
    return null
  return hasBalanceOutput(m.capabilities)
})

const typeLockedBy = computed(() => pluginState.value.manifest?.name ?? null)

watch(open, (v) => {
  if (v)
    reset(props.channel)
})

const TYPES: ChannelType[] = ['openai', 'anthropic']
/** `custom` only comes from a custom-protocol plugin (the select is then locked). */
const typeOptions = computed<ChannelType[]>(() => (form.type === 'custom' ? [...TYPES, 'custom'] : TYPES))
const SCOPES: ChannelScope[] = ['private', 'shared', 'global']
const FORBIDDEN_HEADERS = new Set(['authorization', 'x-api-key', 'host', 'content-length', 'connection', 'transfer-encoding', 'cookie', 'te', 'upgrade', 'keep-alive', 'proxy-authorization', 'proxy-connection', 'content-type', 'accept-encoding'])

const baseUrlHint = computed(() => CHANNEL_BASE_URL_HINTS[form.type])

/** Groups the channel is shared with on the server (non-admins may keep or remove them). */
const currentGroups = computed(() => (current.value?.scope === 'shared' ? normalizeSharedWith(current.value.sharedWith).groups : []))

function validate(): Record<string, string> {
  const e: Record<string, string> = {}
  const name = form.name.trim()
  if (!name || name.length > 64)
    e.name = '长度应为 1–64 个字符'
  try {
    const u = new URL(form.baseUrl.trim())
    if (u.protocol !== 'http:' && u.protocol !== 'https:')
      e.baseUrl = '必须是 http(s) 绝对地址'
    else if (u.username || u.password || u.search || u.hash)
      e.baseUrl = '不能包含用户信息、查询参数或片段'
  }
  catch {
    e.baseUrl = '必须是 http(s) 绝对地址'
  }
  if ((!isEdit.value || form.replaceKey) && !form.apiKey.trim())
    e.apiKey = '请填写上游 API Key'
  else if (form.apiKey.includes('\n'))
    e.apiKey = 'API Key 不能包含换行'
  const rows = form.models.filter(m => m.model.trim() || m.upstreamModel.trim())
  if (rows.length === 0)
    e.models = '至少配置一个模型'
  else if (rows.some(m => !m.model.trim()))
    e.models = '逻辑模型名不能为空'
  else {
    const seen = new Set<string>()
    for (const m of rows) {
      const k = m.model.trim()
      if (seen.has(k)) {
        e.models = `模型「${k}」重复`
        break
      }
      seen.add(k)
    }
  }
  if (!Number.isInteger(form.priority) || form.priority < -1000 || form.priority > 1000)
    e.priority = '范围为 -1000 到 1000 的整数'
  if (!Number.isInteger(form.weight) || form.weight < 1 || form.weight > 1000)
    e.weight = '范围为 1 到 1000 的整数'
  if (!Number.isInteger(form.timeoutSeconds) || form.timeoutSeconds < -1)
    e['config.timeoutSeconds'] = '填写秒数；0 表示默认 60 秒，-1 表示不限制'
  for (const h of form.headers) {
    const k = h.key.trim()
    if (!k && !h.value)
      continue
    if (!/^[\w-]{1,64}$/.test(k) || FORBIDDEN_HEADERS.has(k.toLowerCase()) || /[\r\n]/.test(h.value)) {
      e['config.headers'] = `请求头「${k || '（空）'}」不允许或格式无效（认证头由 API Key 自动设置）`
      break
    }
  }
  const threshold = balanceThresholdError(form.balanceBelow)
  if (threshold)
    e['alerts.balanceBelow'] = threshold
  if (form.scope === 'global' && !props.canManage)
    e.scope = '只有渠道管理员可以发布全局渠道'
  // phase5-api.md §5.2: only channels.manage may add groups (existing ones may stay or go).
  if (form.scope === 'shared' && !props.canManage && addedGroups(currentGroups.value, form.sharedWith.groups).length)
    e['sharedWith.groups'] = GROUP_SHARE_ADMIN_ONLY
  Object.assign(e, validatePluginForm(pluginState.value, current.value?.secretFields))
  return e
}

const otherErrors = computed(() => {
  const known = new Set(['name', 'type', 'baseUrl', 'status', 'apiKey', 'models', 'priority', 'weight', 'config.headers', 'config.timeoutSeconds', 'config.maxTokensField', 'config.authHeader', 'scope', 'sharedWith', 'sharedWith.users', 'sharedWith.groups', 'pluginVersionId', 'alerts', 'alerts.balanceBelow'])
  const schemaProps = pluginState.value.manifest?.configSchema?.properties ?? {}
  // Plugin config / secret errors render inline when the field is on screen.
  const inline = (k: string) => {
    const m = /^(pluginConfig|secrets)\.(.+)$/.exec(k)
    return m !== null && Object.prototype.hasOwnProperty.call(schemaProps, m[2]!)
  }
  return Object.entries(errors.value).filter(([k]) => !known.has(k) && !k.startsWith('config.toolCompat.') && !inline(k))
})

/** Opens the first section with an error and brings the message (or the conflict banner) into view. */
function revealFirstError() {
  if (!tabs.value.find(t => t.value === tab.value)?.mark)
    tab.value = tabs.value.find(t => t.mark)?.value ?? tab.value
  void nextTick(() => {
    Array.from(document.querySelectorAll<HTMLElement>('#channel-form [role=alert]'))
      .find(el => el.offsetParent !== null)
      ?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  })
}

async function submit() {
  formError.value = null
  if (pluginState.value.error || (pluginState.value.pluginId && !pluginState.value.loading && (!pluginState.value.versionId || !pluginState.value.manifest))) {
    formError.value = pluginState.value.error || '请选择有效的插件与版本'
    tab.value = 'basic'
    return
  }
  errors.value = validate()
  if (Object.keys(errors.value).length > 0) {
    formError.value = '请修正标记的字段后再保存'
    revealFirstError()
    return
  }
  if (pluginState.value.loading) {
    formError.value = '插件信息仍在加载，请稍候'
    return
  }
  if (!current.value && !pluginState.value.versionId) {
    formError.value = '请选择插件与版本'
    tab.value = 'basic'
    return
  }
  saving.value = true
  try {
    const body = { ...buildChannelPayload(form, current.value ?? undefined), ...pluginPayload(pluginState.value, !current.value) }
    const saved = current.value
      ? await channelsApi.update(current.value.id, body)
      : await channelsApi.create(body)
    toast.success(current.value ? '渠道已保存' : '渠道已创建')
    emit('saved', saved, !current.value)
    open.value = false
  }
  catch (err) {
    if (isVersionConflict(err)) {
      conflict.value = true
      formError.value = null
    }
    else if (isApiError(err) && (err.code === 'plugin_not_approved' || err.code === 'plugin_disabled')) {
      errors.value = { pluginVersionId: err.message }
      formError.value = err.message
    }
    else if (isApiError(err) && err.code === 'base_url_not_allowed') {
      errors.value = { baseUrl: err.message }
      formError.value = '渠道地址不被允许'
    }
    else if (isApiError(err) && err.status === 422) {
      errors.value = fieldErrors(err)
      formError.value = err.message
    }
    else {
      formError.value = errorMessage(err)
    }
    // After the state changes above so the error nodes exist when the tick flushes.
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
    const latest = await channelsApi.get(current.value.id)
    if (!isFullChannel(latest)) {
      formError.value = '你已无权管理该渠道'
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

function addModelRow() {
  form.models.push({ model: '', upstreamModel: '' })
}
function removeModelRow(i: number) {
  form.models.splice(i, 1)
}
function addHeaderRow() {
  form.headers.push({ key: '', value: '' })
}

const discoverOpen = ref(false)
function onDiscoverAdd(rows: ChannelFormState['models']) {
  form.models = rows
  toast.success('已添加到模型映射，保存后生效')
}

const AUTH_HEADERS: AnthropicAuthHeader[] = ['auto', 'x-api-key', 'bearer', 'both']
function setAuthHeader(v: unknown) {
  if (typeof v === 'string' && (AUTH_HEADERS as string[]).includes(v))
    form.authHeader = v as AnthropicAuthHeader
}

function setMaxTokensField(v: unknown) {
  if (v === 'max_tokens' || v === 'max_completion_tokens')
    form.maxTokensField = v as MaxTokensField
}
function setType(v: unknown) {
  if (v === 'openai' || v === 'anthropic')
    form.type = v
}
function setScope(v: unknown) {
  if (v === 'private' || v === 'shared' || v === 'global')
    form.scope = v
}
</script>

<template>
  <Sheet v-model:open="open">
    <SheetContent class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[90vw] data-[side=right]:lg:max-w-5xl" @interact-outside="(e: Event) => saving && e.preventDefault()">
      <SheetHeader class="border-b">
        <SheetTitle>{{ isEdit ? `编辑渠道：${current?.name}` : '新建渠道' }}</SheetTitle>
        <SheetDescription>
          渠道是一个上游服务端点及其凭据。网关按模型映射、优先级和权重在可用渠道间路由请求。
        </SheetDescription>
      </SheetHeader>

      <form id="channel-form" class="bg-muted/30 flex-1 space-y-6 overflow-y-auto p-4 [--section-top:0px] sm:p-6" novalidate @submit.prevent="submit">
        <Alert v-if="conflict" variant="destructive">
          <CircleAlert />
          <AlertTitle>该渠道已被他人修改</AlertTitle>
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

        <SectionTabs v-model="tab" :sections="tabs" label="渠道设置分组">
          <template #basic>
            <PluginSection
              :key="pluginKey"
              v-model:state="pluginState"
              :channel="current"
              :errors="errors"
              @manifest="onPluginManifest"
            />

            <SettingGroup title="基本信息">
              <SettingRow label="名称" for="ch-name" :error="errors.name">
                <Input id="ch-name" v-model="form.name" maxlength="64" required placeholder="例如：OpenAI 主账号" :aria-invalid="!!errors.name" />
              </SettingRow>
              <SettingRow layout="switch" label="启用" for="ch-status" :description="form.status === 'enabled' ? '正在参与路由。' : '已停用，不参与路由。'">
                <Switch id="ch-status" :model-value="form.status === 'enabled'" @update:model-value="(v: boolean) => (form.status = v ? 'enabled' : 'disabled')" />
              </SettingRow>
              <SettingRow label="类型" for="ch-type" :error="errors.type" :description="typeLockedBy ? `由插件「${typeLockedBy}」决定，切换插件可更改。` : isEdit ? '请通过切换插件修改协议类型。' : undefined">
                <Select :model-value="form.type" :disabled="isEdit || !!typeLockedBy" @update:model-value="setType">
                  <SelectTrigger id="ch-type" class="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="t in typeOptions" :key="t" :value="t">
                      {{ CHANNEL_TYPE_LABELS[t] }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </SettingRow>
            </SettingGroup>

            <SettingGroup title="地址与凭据">
              <SettingRow layout="stacked" label="Base URL" for="ch-base" :error="errors.baseUrl" :description="baseUrlHint.hint">
                <Input id="ch-base" v-model="form.baseUrl" type="url" required :placeholder="baseUrlHint.example" class="font-mono text-xs" :aria-invalid="!!errors.baseUrl" />
              </SettingRow>
              <SettingRow v-if="isEdit && current?.secret.set" layout="switch" label="更换 API Key" for="ch-replace-key">
                <template #badge>
                  <Badge variant="outline" class="font-mono font-normal">
                    <KeyRound />
                    {{ current.secret.hint || '已设置' }}
                  </Badge>
                </template>
                <Switch id="ch-replace-key" :model-value="form.replaceKey" @update:model-value="(v: boolean) => { form.replaceKey = v; if (!v) form.apiKey = '' }" />
              </SettingRow>
              <SettingRow v-if="!isEdit || form.replaceKey" layout="stacked" :label="isEdit ? '新的 API Key' : 'API Key'" for="ch-key" :error="errors.apiKey" description="加密存储，保存后不再显示明文。">
                <Input id="ch-key" v-model="form.apiKey" type="password" autocomplete="new-password" placeholder="sk-…" class="font-mono text-xs" :aria-invalid="!!errors.apiKey" />
              </SettingRow>
            </SettingGroup>
          </template>

          <template #models>
            <SettingGroup title="模型映射">
              <template #description>
                左侧为对外的逻辑模型名（客户端请求中的 model），右侧为发往上游的模型名；右侧留空表示与逻辑名相同。
                <template v-if="form.type === 'openai'">
                  「上游协议」选择该模型在上游使用的 OpenAI 接口：只支持 Responses 的模型（如部分 GPT 新模型）选 Responses，网关会在 Chat / Anthropic / Responses 之间自动转换。
                </template>
                <template v-if="!isEdit">
                  保存渠道后可从上游自动获取模型列表。
                </template>
              </template>
              <template v-if="isEdit" #action>
                <Button type="button" variant="outline" size="sm" title="使用已保存的 Base URL 与 API Key 请求上游模型列表" @click="discoverOpen = true">
                  <Download />
                  从上游获取模型
                </Button>
              </template>
              <div class="space-y-2 px-6 py-5">
                <div class="text-muted-foreground hidden gap-2 text-xs font-medium sm:grid" :class="modelGridClass">
                  <span>逻辑模型</span><span>上游模型</span><span v-if="form.type === 'openai'">上游协议</span><span class="w-9" />
                </div>
                <div v-for="(m, i) in form.models" :key="i" class="grid gap-2 max-sm:grid-cols-[1fr_auto] max-sm:border-b max-sm:pb-3 max-sm:*:col-start-1" :class="modelGridClass">
                  <Input v-model="m.model" placeholder="gpt-4o" class="font-mono text-xs" :aria-label="`第 ${i + 1} 行逻辑模型`" />
                  <Input v-model="m.upstreamModel" :placeholder="m.model || '同逻辑名'" class="font-mono text-xs" :aria-label="`第 ${i + 1} 行上游模型`" />
                  <Select v-if="form.type === 'openai'" :model-value="m.upstreamProtocol ?? 'chat'" @update:model-value="(v) => { m.upstreamProtocol = v === 'responses' ? 'responses' : undefined }">
                    <SelectTrigger class="w-full text-xs" :aria-label="`第 ${i + 1} 行上游协议`">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="chat">
                        Chat Completions
                      </SelectItem>
                      <SelectItem value="responses">
                        Responses
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Button type="button" variant="ghost" size="icon" class="max-sm:col-start-2! max-sm:row-start-1" :aria-label="`删除第 ${i + 1} 行`" @click="removeModelRow(i)">
                    <Trash2 />
                  </Button>
                </div>
                <FieldError v-if="errors.models">
                  {{ errors.models }}
                </FieldError>
              </div>
              <template #footer>
                <span class="text-muted-foreground mr-auto text-xs tabular-nums">共 {{ form.models.filter(m => m.model.trim()).length }} 个模型</span>
                <Button type="button" variant="outline" size="sm" @click="addModelRow">
                  <Plus />
                  添加一行
                </Button>
              </template>
            </SettingGroup>
          </template>

          <template #routing>
            <SettingGroup title="路由" description="同一模型有多个渠道可用时，决定先用哪个。">
              <SettingRow label="优先级" for="ch-priority" :error="errors.priority" description="越大越优先；失败时回退到下一优先级。">
                <Input id="ch-priority" v-model.number="form.priority" type="number" min="-1000" max="1000" step="1" class="tabular-nums" :aria-invalid="!!errors.priority" />
              </SettingRow>
              <SettingRow label="权重" for="ch-weight" :error="errors.weight" description="同优先级内按权重加权随机（1–1000）。">
                <Input id="ch-weight" v-model.number="form.weight" type="number" min="1" max="1000" step="1" class="tabular-nums" :aria-invalid="!!errors.weight" />
              </SettingRow>
              <SettingRow layout="switch" label="永远在线（不熔断）" for="ch-always-on" description="无论失败多少次，请求都照常发往此渠道，熔断器只记录健康状态。适合只有这一个渠道、宁可让请求自己失败也不想被拦截的场景。">
                <Switch id="ch-always-on" v-model="form.alwaysOn" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="告警" data-testid="channel-alerts">
              <SettingRow label="上游余额告警阈值" for="ch-balance-below" :error="errors['alerts.balanceBelow'] ?? errors.alerts">
                <template #description>
                  按插件返回的币种设置。余额低于阈值或预计不足 24 小时时通知渠道所有者和平台渠道管理员。留空不参与告警和弹性周额度检查。
                  <span class="mt-1 block">已设阈值的全局平台渠道，余额低于阈值、预计不足 6 小时或 2 小时内没有可用读数时，暂停相关套餐新开弹性周额度。原有额度不受影响。</span>
                  <span v-if="hasBalanceCapability === false" class="mt-1 block text-amber-700 dark:text-amber-400">当前插件不支持查询余额，请留空以免暂停新开。</span>
                </template>
                <Input id="ch-balance-below" v-model="form.balanceBelow" inputmode="decimal" placeholder="不告警" class="font-mono tabular-nums" :aria-invalid="!!(errors['alerts.balanceBelow'] ?? errors.alerts)" data-testid="channel-balance-below" />
              </SettingRow>
            </SettingGroup>
          </template>

          <template #advanced>
            <SettingGroup title="接口支持">
              <SettingRow v-if="form.type === 'openai'" layout="switch" label="支持 Responses API" for="ch-responses" description="开启后，客户端的 /v1/responses 请求可以直通到此渠道（上游需支持 OpenAI Responses 接口）。">
                <Switch id="ch-responses" v-model="form.supportsResponses" />
              </SettingRow>
              <SettingRow v-if="form.type === 'openai'" layout="switch" label="支持 Completions（含 FIM）" for="ch-completions">
                <template #description>
                  客户端的 /v1/completions 请求（含 suffix 的 FIM 代码补全）会原样直通到此渠道的 {Base URL}/completions；未开启的渠道不会接收这类请求。
                  例如 DeepSeek 的 FIM 补全需要把 Base URL 设为 <span class="font-mono">https://api.deepseek.com/beta</span>。
                </template>
                <Switch id="ch-completions" v-model="form.supportsCompletions" />
              </SettingRow>
              <SettingRow layout="switch" label="上游请求压缩（Gzip）" for="ch-gzip" description="仅在上游支持 Gzip 请求体时开启。主站和 Edge 会尝试压缩至少 1 KiB 的 Chat、Responses 和 Messages 请求。请求转换后再压缩，带签名 Hook 的插件跳过压缩。">
                <Switch id="ch-gzip" v-model="form.gzipRequests" />
              </SettingRow>
              <SettingRow v-if="form.type === 'anthropic' || form.autoCacheControl" layout="switch" label="自动添加缓存标记" for="ch-auto-cache" description="客户端没有写 cache_control 时，由网关在工具、系统提示词和最后一条消息上添加，让多轮对话命中上游缓存。写入缓存通常比普通输入贵约 25%，内容不会重复使用时反而增加费用。">
                <Switch id="ch-auto-cache" v-model="form.autoCacheControl" />
              </SettingRow>
              <SettingRow v-if="form.type === 'openai'" label="输出上限字段" for="ch-maxtokens" :error="errors['config.maxTokensField']" description="跨协议转换到此渠道时，输出 token 上限使用的字段名。">
                <Select :model-value="form.maxTokensField" @update:model-value="setMaxTokensField">
                  <SelectTrigger id="ch-maxtokens" class="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="max_tokens">
                      max_tokens（默认）
                    </SelectItem>
                    <SelectItem value="max_completion_tokens">
                      max_completion_tokens
                    </SelectItem>
                  </SelectContent>
                </Select>
              </SettingRow>
              <SettingRow v-if="form.type === 'anthropic'" label="认证方式" for="ch-auth" :error="errors['config.authHeader']" description="密钥放在哪个请求头。第三方 Anthropic 兼容服务有的只认 x-api-key，有的只认 Authorization: Bearer（对应 Claude Code 的 ANTHROPIC_AUTH_TOKEN）。">
                <Select :model-value="form.authHeader" @update:model-value="setAuthHeader">
                  <SelectTrigger id="ch-auth" class="w-full" data-testid="channel-auth-header">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">
                      自动（官方只发 x-api-key，第三方两种都发）
                    </SelectItem>
                    <SelectItem value="x-api-key">
                      x-api-key
                    </SelectItem>
                    <SelectItem value="bearer">
                      Authorization: Bearer
                    </SelectItem>
                    <SelectItem value="both">
                      两种都发
                    </SelectItem>
                  </SelectContent>
                </Select>
              </SettingRow>
            </SettingGroup>
            <ToolCompatSection
              v-model:policy="form.toolPolicy" v-model:overrides="form.toolOverrides"
              :models="form.models.map(m => m.model.trim()).filter(Boolean)" :errors="errors"
            />
            <SettingGroup title="请求">
              <SettingRow label="响应头超时" for="ch-timeout" :error="errors['config.timeoutSeconds']" description="等待上游响应头的时间，不限制流式响应的总时长。0 = 默认 60 秒，-1 = 不限制；画图、大文件上传等要很久才返回的渠道可设为不限制。">
                <UnitInput id="ch-timeout" v-model.number="form.timeoutSeconds" type="number" min="-1" step="1" suffix="秒" :aria-invalid="!!errors['config.timeoutSeconds']" />
              </SettingRow>
              <SettingRow layout="stacked" label="自定义请求头" :error="errors['config.headers']" description="最多 20 个；不能包含 Authorization、x-api-key 等认证与连接相关的头。">
                <div class="space-y-2">
                  <div v-for="(h, i) in form.headers" :key="i" class="grid grid-cols-[1fr_1fr_auto] gap-2">
                    <Input v-model="h.key" placeholder="X-Header-Name" class="font-mono text-xs" :aria-label="`第 ${i + 1} 个请求头名称`" />
                    <Input v-model="h.value" placeholder="值" class="font-mono text-xs" :aria-label="`第 ${i + 1} 个请求头值`" />
                    <Button type="button" variant="ghost" size="icon" :aria-label="`删除第 ${i + 1} 个请求头`" @click="form.headers.splice(i, 1)">
                      <Trash2 />
                    </Button>
                  </div>
                  <Button type="button" variant="outline" size="sm" @click="addHeaderRow">
                    <Plus />
                    添加请求头
                  </Button>
                </div>
              </SettingRow>
            </SettingGroup>
          </template>

          <template #sharing>
            <SettingGroup title="共享" description="谁可以使用这个渠道。">
              <SettingRow label="范围" for="ch-scope" :error="errors.scope" :description="SCOPE_DESCRIPTIONS[form.scope]">
                <Select :model-value="form.scope" @update:model-value="setScope">
                  <SelectTrigger id="ch-scope" class="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="s in SCOPES" :key="s" :value="s" :disabled="s === 'global' && !canManage && current?.scope !== 'global'">
                      {{ SCOPE_LABELS[s] }}{{ s === 'global' && !canManage ? '（需要渠道管理权限）' : '' }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </SettingRow>
              <SettingRow v-if="ownPrivate" layout="switch" label="允许 Edge 直连" for="ch-edge">
                <template #description>
                  {{ edgeFailed ? '节点授权加载失败' : edgeNodes.length ? `可用节点 · ${edgeNodes.join('、')}` : '暂无授权节点' }}。使用对应节点的 API 地址时生效，渠道仍仅限自己使用。
                  <span class="mt-1 block text-amber-700 dark:text-amber-400">
                    开启后，当前和今后获授权的节点可接触请求正文和上游凭据。
                    <strong v-if="/^http:\/\//i.test(form.baseUrl.trim())">HTTP 上游会明文传输正文和凭据。</strong>
                  </span>
                </template>
                <Switch id="ch-edge" v-model="form.edgeEnabled" :disabled="!edgeNodes.length && !form.edgeEnabled" />
              </SettingRow>
              <SettingRow v-if="form.scope === 'shared'" layout="stacked" label="共享给" for="ch-share" :error="errors.sharedWith ?? errors['sharedWith.users'] ?? errors['sharedWith.groups']" :description="canManage ? '被邀请的用户需要在「渠道 → 共享给我的」中接受后才能使用此渠道；用户组的成员无需接受。他们用自己的 API Key 调用，看不到 Base URL 与凭据。' : '被邀请的用户需要在「渠道 → 共享给我的」中接受后才能使用此渠道（对他们不计费，上游费用由你承担）。他们看不到 Base URL 与凭据。'">
                <SharePicker id="ch-share" v-model="form.sharedWith" :can-share-groups="canManage" :shares="current ? current.shares : []" />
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
        <Button type="submit" form="channel-form" :disabled="saving || conflict">
          <Loader2 v-if="saving" class="animate-spin" />
          {{ isEdit ? '保存' : '创建' }}
        </Button>
      </SheetFooter>
    </SheetContent>
  </Sheet>

  <DiscoverModelsDialog
    v-if="current"
    v-model:open="discoverOpen"
    :channel-id="current.id"
    :models="form.models"
    @add="onDiscoverAdd"
  />
</template>

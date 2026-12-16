<script setup lang="ts">
import type { ColumnId } from './logColumns'
import { availableColumns, visibleColumns, inputTokens, cacheLabel, tpsLabel } from './logColumns'
import { Checkbox } from '@/components/ui/checkbox'
import FirstByteBreakdown from './FirstByteBreakdown.vue'
import type { FallbackAttempt, GatewayKey, RequestLog, User } from '@/lib/types'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ChevronDown, ChevronRight, Columns3, RefreshCw, Radio, ScrollText, UserRound, X } from '@lucide/vue'
import { useIntervalFn, useStorage } from '@vueuse/core'
import ClientBadge from '@/components/ClientBadge.vue'
import CopyButton from '@/components/CopyButton.vue'
import DataPagination from '@/components/DataPagination.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SuggestInput from '@/components/SuggestInput.vue'
import TimeRangePicker from '@/components/TimeRangePicker.vue'
import UserPicker from '@/components/UserPicker.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useCurrency } from '@/composables/useCurrency'
import { useRangeQuery } from '@/composables/useRangeQuery'
import { keysApi, logsApi, modelsApi } from '@/lib/endpoints'
import { formatAudioSeconds, isAudioInbound } from '@/lib/audio'
import { formatDateTime, formatMs, formatNumber } from '@/lib/format'
import { logMultiplier } from '@/lib/groups'
import PriceTierLogBadge from '@/components/pricing/PriceTierLogBadge.vue'
import { tierLabel } from '@/lib/priceTiers'
import { ERROR_CLASS_HINTS, INBOUND_LABELS } from '@/lib/labels'
import { isOutcome, OUTCOME_CLASSES, OUTCOME_HINTS, OUTCOME_LABELS, OUTCOMES } from '@/lib/affinity'
import { isAbortError, queryInt, queryStr } from '@/lib/query'
import { useAuthStore } from '@/stores/auth'
import { useClientsStore } from '@/stores/clients'

const PAGE_SIZE = 50
const ALL = 'all'

const auth = useAuthStore()
const clients = useClientsStore()
const route = useRoute()
const router = useRouter()
const { money } = useCurrency()

const seeAll = computed(() => auth.can('stats.all'))
const canSeeSubscriptions = computed(() => auth.can('billing.manage'))

const effortLabels: Record<string, string> = {
  default: '未指定',
  disabled: '已关闭',
  enabled: '已开启',
  adaptive: '自适应',
  between_tools: '仅工具间思考',
  unknown: '未知档位',
}

function effortLabel(value?: string) {
  if (!value)
    return '未记录'
  if (value.startsWith('budget:'))
    return `预算 ${value.slice(7)} tokens`
  return effortLabels[value] ?? value
}

function effortSummary(a?: FallbackAttempt) {
  if (!a || (!a.requestedEffort && !a.upstreamEffort))
    return ''
  if (a.requestedEffort === a.upstreamEffort)
    return a.requestedEffort === 'default' ? '' : effortLabel(a.requestedEffort)
  return `${effortLabel(a.requestedEffort)} → ${effortLabel(a.upstreamEffort)}`
}

/** Served by a fallback model of a route rule (Round 5 `servedModel`). */
function isFallback(l: RequestLog): l is RequestLog & { servedModel: string } {
  return typeof l.servedModel === 'string' && l.servedModel !== '' && l.servedModel !== l.model
}

/** Served by the user's own or a shared channel (phase5-api.md §1): not billed. */
function freeTier(l: RequestLog): 'own' | 'shared' | null {
  return l.channelTier === 'own' || l.channelTier === 'shared' ? l.channelTier : null
}
const TIER_BADGES = {
  own: { label: '自有渠道', cls: 'border-emerald-500/50 text-emerald-700 dark:text-emerald-400', title: '由该用户自己的渠道提供服务：不计费、不计入套餐额度' },
  shared: { label: '共享渠道', cls: 'border-sky-500/50 text-sky-700 dark:text-sky-400', title: '由其他用户共享的渠道提供服务：不计费、不计入套餐额度' },
} as const
function tierBadge(l: RequestLog) {
  const t = freeTier(l)
  return t ? TIER_BADGES[t] : null
}

/** Output images of an image request (phase7 §1.1); 0 for everything else / older backends. */
function imageCount(l: RequestLog): number {
  return typeof l.imageCount === 'number' && l.imageCount > 0 ? l.imageCount : 0
}
function isImageRequest(l: RequestLog): boolean {
  return l.inbound.startsWith('openai.images') || imageCount(l) > 0 || (l.usage.imageInputTokens ?? 0) > 0
}

/** phase9 §1.1: seconds of input audio (transcriptions / translations); 0 otherwise / older backends. */
function audioSeconds(l: RequestLog): number {
  return typeof l.audioSeconds === 'number' && l.audioSeconds > 0 ? l.audioSeconds : 0
}
function isAudioRequest(l: RequestLog): boolean {
  return isAudioInbound(l.inbound) || audioSeconds(l) > 0 || (l.usage.audioInputTokens ?? 0) > 0 || (l.usage.audioOutputTokens ?? 0) > 0
}
const USAGE_ESTIMATED_HINT = '上游未返回用量，仅按每次请求费用计费（估算）'
/**
 * Audio request without upstream usage (`usageEstimated`; the server mirrors it in
 * `usage.estimated`): shown as "估算" instead of the token-estimate badge.
 */
function audioUsageEstimated(l: RequestLog): boolean {
  return isAudioRequest(l) && (l.usageEstimated === true || l.usage.estimated)
}

function isOwn(l: RequestLog): boolean {
  return !l.user || l.user.id === auth.user?.id
}
const range = useRangeQuery('24h', ['1h', '24h', '7d', 'custom'])

const page = computed(() => queryInt(route.query.page, 1))
const model = computed(() => queryStr(route.query.model))
const status = computed(() => queryStr(route.query.status) || ALL)
/** Request kind; model requests by default, so model lists and unknown endpoints stay out of the way. */
type Kind = 'model' | 'other' | 'all'
const KIND_DEFAULT = 'model'
const kind = computed<Kind>(() => {
  const v = queryStr(route.query.kind)
  return v === 'other' || v === 'all' ? v : KIND_DEFAULT
})
const keyId = computed(() => queryStr(route.query.keyId) || ALL)
const userId = computed(() => (seeAll.value ? queryStr(route.query.userId) : ''))
/** phase12 §4: session affinity outcome filter ('any' = an affinity rule applied). */
const affinity = computed(() => {
  const v = queryStr(route.query.affinity)
  return v === 'any' || isOutcome(v) ? v : ALL
})
/** phase13 §3: detected client id (validated by the server; the known list is GET /api/clients). */
const client = computed(() => queryStr(route.query.client) || ALL)
const modelInput = ref(model.value)
watch(model, v => (modelInput.value = v))

function setQuery(next: Record<string, string | number | undefined>) {
  const q: Record<string, unknown> = { ...route.query }
  for (const [k, v] of Object.entries(next))
    q[k] = v === undefined || v === '' || (v === ALL && k !== 'kind') || (k === 'page' && v === 1) || (k === 'kind' && v === KIND_DEFAULT) ? undefined : String(v)
  void router.replace({ query: q as Record<string, string> })
}
function applyModelFilter() {
  if (modelInput.value.trim() !== model.value)
    setQuery({ model: modelInput.value.trim(), page: undefined })
}

const items = ref<RequestLog[]>([])
const total = ref(0)
const loading = ref(false)
const loadError = ref<unknown>(null)
let controller: AbortController | null = null

async function load(opts: { silent?: boolean } = {}) {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  if (!opts.silent)
    loading.value = true
  try {
    const { from, to } = range.resolve()
    const res = await logsApi.list({
      page: page.value,
      pageSize: PAGE_SIZE,
      from,
      to,
      model: model.value || undefined,
      status: status.value === ALL ? undefined : status.value as 'success' | 'rejected' | 'error',
      kind: kind.value,
      keyId: keyId.value === ALL ? undefined : keyId.value,
      userId: userId.value || undefined,
      affinity: affinity.value === ALL ? undefined : affinity.value,
      client: client.value === ALL ? undefined : client.value,
    }, ctrl.signal)
    items.value = res.items
    total.value = res.total
    loadError.value = null
  }
  catch (err) {
    if (!isAbortError(err))
      loadError.value = err
  }
  finally {
    if (controller === ctrl)
      loading.value = false
  }
}

watch(() => route.query, () => void load(), { immediate: true, deep: true })
onBeforeUnmount(() => controller?.abort())

// ---------- auto refresh ----------
const autoRefresh = ref(false)
const { pause, resume } = useIntervalFn(() => {
  if (!loading.value && document.visibilityState === 'visible')
    void load({ silent: true })
}, 10_000, { immediate: false })
watch(autoRefresh, v => (v ? resume() : pause()))

// ---------- filter options ----------
const modelOptions = ref<string[]>([])
const keys = ref<GatewayKey[]>([])
onMounted(async () => {
  void clients.ensureLoaded()
  const [m, k] = await Promise.allSettled([modelsApi.list(), auth.can('keys.own') ? keysApi.list() : Promise.resolve({ items: [] as GatewayKey[] })])
  if (m.status === 'fulfilled')
    modelOptions.value = m.value.items.map(e => e.model)
  if (k.status === 'fulfilled')
    keys.value = k.value.items
})

// User filter (stats.all)
const userPick = ref<string[]>(userId.value ? [userId.value] : [])
const userLabel = ref<string | null>(null)
const userPopover = ref(false)
watch(userId, (v) => {
  if (!v) {
    userPick.value = []
    userLabel.value = null
  }
})
function onUserPicked(u: User | null) {
  userLabel.value = u?.displayName ?? null
  userPopover.value = false
}
watch(userPick, v => setQuery({ userId: v[0], page: undefined }))

const hasFilters = computed(() => !!model.value || status.value !== ALL || kind.value !== KIND_DEFAULT || keyId.value !== ALL || !!userId.value || affinity.value !== ALL || client.value !== ALL)
function clearFilters() {
  setQuery({ model: undefined, status: undefined, kind: undefined, keyId: undefined, userId: undefined, affinity: undefined, client: undefined, page: undefined })
}

// ---------- rows ----------
const expanded = ref<Set<string>>(new Set())
function toggleRow(id: string) {
  const next = new Set(expanded.value)
  if (next.has(id))
    next.delete(id)
  else
    next.add(id)
  expanded.value = next
}

function statusClass(code: number): string {
  if (code >= 500)
    return 'border-destructive/50 text-destructive'
  if (code >= 400)
    return 'border-amber-500/50 text-amber-700 dark:text-amber-400'
  return 'border-emerald-500/40 text-emerald-700 dark:text-emerald-400'
}

const choices = computed(() => availableColumns(seeAll.value))
const storageKey = computed(() => `omnigate:logs:columns:v1:${auth.user?.id ?? 'guest'}:${seeAll.value ? 'all' : 'own'}`)
const preference = useStorage<ColumnId[]>(storageKey, [], undefined, { writeDefaults: false })
const displayed = computed(() => visibleColumns(seeAll.value, preference.value))
const selected = computed(() => new Set(displayed.value.map(c => c.id)))
function toggleColumn(id: ColumnId) {
  const next = new Set(selected.value)
  if (next.has(id))
    next.delete(id)
  else
    next.add(id)
  if (next.size)
    preference.value = [...next]
}
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="请求日志">
      <template #actions>
        <Popover>
          <PopoverTrigger as-child>
            <Button variant="outline" size="sm">
              <Columns3 />显示列
            </Button>
          </PopoverTrigger>
          <PopoverContent align="end" class="w-72 max-w-[90vw] p-3">
            <div class="mb-2 flex items-center justify-between">
              <span class="text-sm font-medium">显示列 · {{ displayed.length }}/{{ choices.length }}</span>
              <Button variant="ghost" size="sm" @click="preference = []">
                恢复默认
              </Button>
            </div>
            <div class="grid max-h-[55vh] grid-cols-2 gap-x-1 overflow-y-auto">
              <Label v-for="c in choices" :key="c.id" class="hover:bg-muted flex cursor-pointer items-center gap-2 rounded px-2 py-2 text-xs">
                <Checkbox :model-value="selected.has(c.id)" :disabled="selected.size === 1 && selected.has(c.id)" @update:model-value="toggleColumn(c.id)" />
                {{ c.label }}
              </Label>
            </div>
          </PopoverContent>
        </Popover>
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="autoRefresh" aria-label="自动刷新" />
          <span class="flex items-center gap-1">
            <Radio v-if="autoRefresh" class="size-3.5 animate-pulse text-emerald-600 dark:text-emerald-400" />
            自动刷新（10 秒）
          </span>
        </label>
        <Button variant="outline" size="sm" :disabled="loading" @click="load()">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
          刷新
        </Button>
      </template>
    </PageHeader>

    <Card>
      <CardContent class="space-y-4">
        <div class="flex flex-col gap-2 xl:flex-row xl:flex-wrap xl:items-center">
          <TimeRangePicker
            v-model:preset="range.preset.value"
            :custom-from="range.customFromLocal.value"
            :custom-to="range.customToLocal.value"
            @apply="range.applyCustom"
          />
          <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap">
            <form class="col-span-2 flex gap-2 sm:col-span-1" @submit.prevent="applyModelFilter">
              <SuggestInput v-model="modelInput" :options="modelOptions" placeholder="模型" mono clearable class="w-full sm:w-44" aria-label="按模型过滤" @select="applyModelFilter" @clear="applyModelFilter" @change="applyModelFilter" />
            </form>
            <Select :model-value="kind" @update:model-value="(v) => setQuery({ kind: String(v), page: undefined })">
              <SelectTrigger class="w-full sm:w-32" aria-label="按请求类型过滤" data-testid="kind-filter">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="model">
                  模型请求
                </SelectItem>
                <SelectItem value="other" title="模型列表、账户查询、未知接口、协议层拒绝等">
                  其他请求
                </SelectItem>
                <SelectItem value="all">
                  全部请求
                </SelectItem>
              </SelectContent>
            </Select>
            <Select :model-value="status" @update:model-value="(v) => setQuery({ status: String(v), page: undefined })">
              <SelectTrigger class="w-full sm:w-32" aria-label="按状态过滤">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL">
                  全部状态
                </SelectItem>
                <SelectItem value="success">
                  成功
                </SelectItem>
                <SelectItem value="rejected">
                  请求拒绝（4xx）
                </SelectItem>
                <SelectItem value="error">
                  服务失败（5xx）
                </SelectItem>
              </SelectContent>
            </Select>
            <Select :model-value="keyId" @update:model-value="(v) => setQuery({ keyId: String(v), page: undefined })">
              <SelectTrigger class="w-full sm:w-40" aria-label="按 API Key 过滤">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL">
                  全部 Key
                </SelectItem>
                <SelectItem v-for="k in keys" :key="k.id" :value="k.id">
                  {{ k.name }}
                </SelectItem>
                <SelectItem v-if="keyId !== ALL && !keys.some(k => k.id === keyId)" :value="keyId">
                  {{ keyId.slice(0, 8) }}…
                </SelectItem>
              </SelectContent>
            </Select>
            <Select :model-value="affinity" @update:model-value="(v) => setQuery({ affinity: String(v), page: undefined })">
              <SelectTrigger class="w-full sm:w-36" aria-label="按会话亲和过滤" data-testid="affinity-filter">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL">
                  全部会话
                </SelectItem>
                <SelectItem value="any">
                  会话亲和生效
                </SelectItem>
                <SelectItem v-for="o in OUTCOMES" :key="o" :value="o">
                  亲和：{{ OUTCOME_LABELS[o] }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Select :model-value="client" @update:model-value="(v) => setQuery({ client: String(v), page: undefined })">
              <SelectTrigger class="w-full sm:w-40" aria-label="按客户端过滤" data-testid="client-filter">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL">
                  全部客户端
                </SelectItem>
                <SelectGroup v-for="g in clients.groups" :key="g.kind">
                  <SelectLabel>{{ g.label }}</SelectLabel>
                  <SelectItem v-for="c in g.items" :key="c.id" :value="c.id">
                    {{ c.name }}
                  </SelectItem>
                </SelectGroup>
                <SelectItem v-if="client !== ALL && !clients.byId.has(client)" :value="client">
                  {{ client }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Popover v-if="seeAll" v-model:open="userPopover">
              <PopoverTrigger as-child>
                <Button variant="outline" class="w-full justify-start font-normal sm:w-auto">
                  <UserRound />
                  <span class="truncate">{{ userId ? (userLabel ?? `${userId.slice(0, 8)}…`) : '全部用户' }}</span>
                </Button>
              </PopoverTrigger>
              <PopoverContent align="start" class="w-80 gap-2">
                <Label>按用户过滤</Label>
                <UserPicker v-model="userPick" :multiple="false" @pick="onUserPicked" />
              </PopoverContent>
            </Popover>
            <Button v-if="hasFilters" variant="ghost" size="sm" class="self-center" @click="clearFilters">
              <X />
              清除过滤
            </Button>
          </div>
        </div>

        <ErrorState v-if="loadError" :error="loadError" @retry="load()" />
        <div v-else-if="loading && items.length === 0" class="space-y-2">
          <Skeleton v-for="i in 8" :key="i" class="h-10 w-full" />
        </div>
        <EmptyState
          v-else-if="items.length === 0"
          :icon="ScrollText"
          title="没有请求记录"
          :description="hasFilters ? '当前时间范围与过滤条件下没有请求。' : '当前时间范围内没有请求。使用 API Key 调用网关后，请求会出现在这里。'"
        />
        <div v-else class="overflow-x-auto" :class="loading ? 'opacity-60 transition-opacity' : ''">
          <Table class="text-xs">
            <TableHeader>
              <TableRow>
                <TableHead class="w-6" />
                <TableHead v-for="c in displayed" :key="c.id" :class="{ 'text-right': c.numeric }" :title="c.hint">
                  {{ c.label }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <template v-for="l in items" :key="l.id">
                <TableRow class="cursor-pointer" :aria-expanded="expanded.has(l.id)" @click="toggleRow(l.id)">
                  <TableCell class="pr-0">
                    <ChevronDown v-if="expanded.has(l.id)" class="text-muted-foreground size-3.5" />
                    <ChevronRight v-else class="text-muted-foreground size-3.5" />
                  </TableCell>
                  <TableCell v-if="selected.has('time')" class="whitespace-nowrap tabular-nums">
                    {{ formatDateTime(l.startedAt) }}
                  </TableCell>
                  <TableCell v-if="selected.has('user')" class="max-w-28 truncate">
                    {{ l.user?.displayName || '—' }}
                  </TableCell>
                  <TableCell v-if="selected.has('client')" class="max-w-32">
                    <ClientBadge :client="l.client" />
                  </TableCell>
                  <TableCell v-if="selected.has('model')" class="font-mono">
                    <span class="block max-w-48 truncate" :title="l.upstreamModel && l.upstreamModel !== l.model ? `${l.model} → ${l.upstreamModel}` : l.model">
                      {{ l.model }}<template v-if="l.upstreamModel && l.upstreamModel !== l.model && l.upstreamModel !== l.servedModel">
                        <span class="text-muted-foreground"> → {{ l.upstreamModel }}</span>
                      </template>
                    </span>
                    <span v-if="effortSummary(l.fallbackPath?.at(-1))" class="text-muted-foreground block text-xs" title="请求档位 → 最后一次尝试的上游档位">
                      推理 {{ effortSummary(l.fallbackPath?.at(-1)) }}
                    </span>
                    <Badge
                      v-if="isFallback(l)"
                      variant="outline"
                      class="mt-0.5 h-4 max-w-48 border-violet-500/50 px-1 font-sans text-[10px] text-violet-700 dark:text-violet-400"
                      :title="`请求的模型 ${l.model} 的渠道均失败，改用回退模型 ${l.servedModel} 提供服务（按 ${l.servedModel} 计价）`"
                      data-testid="served-model"
                    >
                      <span class="truncate">回退 → {{ l.servedModel }}</span>
                    </Badge>
                  </TableCell>
                  <TableCell v-if="selected.has('channel')">
                    <div class="flex max-w-48 flex-wrap items-center gap-1">
                      <Badge v-if="l.channelName" variant="secondary" class="min-w-0 max-w-full" :title="l.channelName">
                        <span class="truncate">{{ l.channelName }}</span>
                      </Badge>
                      <span v-else>—</span>
                      <Badge
                        v-if="freeTier(l)"
                        variant="outline"
                        class="h-4 shrink-0 px-1 text-[10px]"
                        :class="tierBadge(l)?.cls"
                        :title="tierBadge(l)?.title"
                        data-testid="channel-tier"
                      >
                        {{ tierBadge(l)?.label }}
                      </Badge>
                      <Badge v-if="l.attempts > 1" variant="outline" class="h-4 shrink-0 px-1 text-[10px]" :title="`共尝试 ${l.attempts} 次`">
                        ×{{ l.attempts }}
                      </Badge>
                      <Badge
                        v-if="isOutcome(l.affinity)"
                        variant="outline"
                        class="h-4 shrink-0 px-1 text-[10px]"
                        :class="OUTCOME_CLASSES[l.affinity]"
                        :title="`会话亲和（${l.affinityRule ?? '—'}）：${OUTCOME_HINTS[l.affinity]}`"
                        data-testid="affinity-badge"
                      >
                        亲和·{{ OUTCOME_LABELS[l.affinity] }}
                      </Badge>
                    </div>
                  </TableCell>
                  <TableCell v-if="selected.has('entryNode')">
                    {{ l.fallbackPath?.at(-1)?.entryNode ?? '—' }}
                  </TableCell>
                  <TableCell v-if="selected.has('executionNode')">
                    {{ l.fallbackPath?.at(-1)?.executionNode ?? '—' }}
                  </TableCell>
                  <TableCell v-if="selected.has('protocol')">
                    <Badge variant="secondary" class="text-[10px]">
                      {{ INBOUND_LABELS[l.inbound] ?? l.inbound }}
                    </Badge>
                    <span v-if="l.path" class="text-muted-foreground block max-w-64 truncate font-mono text-xs" :title="`${l.method} ${l.path}`">{{ l.method }} {{ l.path }}</span>
                  </TableCell>
                  <TableCell v-if="selected.has('stream')">
                    {{ l.stream ? '是' : '否' }}
                  </TableCell>
                  <TableCell v-if="selected.has('status')">
                    <Badge variant="outline" class="tabular-nums" :class="statusClass(l.statusCode)">
                      {{ l.statusCode }}
                    </Badge>
                  </TableCell>
                  <TableCell v-if="selected.has('error')" class="font-mono" :title="l.errorClass ? ERROR_CLASS_HINTS[l.errorClass] : undefined">
                    {{ l.errorClass ?? '—' }}
                  </TableCell>
                  <TableCell v-if="selected.has('ttft')" class="text-right whitespace-nowrap tabular-nums">
                    {{ formatMs(l.ttftMs) }}
                  </TableCell>
                  <TableCell v-if="selected.has('duration')" class="text-right whitespace-nowrap tabular-nums">
                    {{ formatMs(l.durationMs) }}
                  </TableCell>
                  <TableCell v-if="selected.has('tokens')" class="text-right whitespace-nowrap tabular-nums">
                    <span :title="`不含缓存 ${formatNumber(l.usage.input)} · 缓存读 ${formatNumber(l.usage.cacheRead)} · 缓存写 ${formatNumber(l.usage.cacheWrite)}`">{{ formatNumber(inputTokens(l.usage)) }}</span> / {{ formatNumber(l.usage.output) }}
                    <Badge v-if="l.usage.estimated && !audioUsageEstimated(l)" variant="outline" class="ml-1 h-4 border-amber-500/50 px-1 text-[10px] text-amber-700 dark:text-amber-400" title="上游未返回用量，Token 数为网关估算">
                      估
                    </Badge>
                    <Badge
                      v-if="imageCount(l)"
                      variant="outline"
                      class="ml-1 h-4 border-pink-500/50 px-1 text-[10px] text-pink-700 dark:text-pink-400"
                      :title="`输出 ${imageCount(l)} 张图片${l.usage.imageInputTokens ? `；图片输入 ${formatNumber(l.usage.imageInputTokens)} tokens` : ''}`"
                      data-testid="image-count"
                    >
                      {{ imageCount(l) }} 张图
                    </Badge>
                    <Badge
                      v-if="audioSeconds(l)"
                      variant="outline"
                      class="ml-1 h-4 border-orange-500/50 px-1 text-[10px] text-orange-700 dark:text-orange-400"
                      :title="`输入音频 ${formatAudioSeconds(audioSeconds(l))}（${formatNumber(audioSeconds(l))} 秒）`"
                      data-testid="audio-seconds"
                    >
                      {{ formatAudioSeconds(audioSeconds(l)) }}
                    </Badge>
                    <Badge
                      v-if="audioUsageEstimated(l)"
                      variant="outline"
                      class="ml-1 h-4 border-amber-500/50 px-1 text-[10px] text-amber-700 dark:text-amber-400"
                      :title="USAGE_ESTIMATED_HINT"
                      data-testid="usage-estimated"
                    >
                      估算
                    </Badge>
                  </TableCell>
                  <TableCell v-if="selected.has('cache')" class="text-right tabular-nums">
                    {{ cacheLabel(l.usage) }}
                  </TableCell>
                  <TableCell v-if="selected.has('tps')" class="text-right tabular-nums" :title="l.stream ? '首字节后输出速度' : '全程平均速度'">
                    {{ tpsLabel(l) }}
                  </TableCell>
                  <template v-if="selected.has('charge')">
                    <TableCell v-if="freeTier(l)" class="text-muted-foreground text-right whitespace-nowrap" :title="tierBadge(l)?.title" data-testid="charge-free">
                      不计费
                    </TableCell>
                    <TableCell v-else-if="l.subscriptionId" class="text-right whitespace-nowrap tabular-nums" title="由套餐订阅覆盖，不扣钱包；按售价折算的金额计入套餐额度">
                      <PriceTierLogBadge v-if="l.priceTier" :above="l.priceTier" class="mr-1" />
                      <Tooltip v-if="logMultiplier(l)">
                        <TooltipTrigger as-child>
                          <Badge variant="outline" class="mr-1 h-4 cursor-help border-violet-500/50 px-1 text-[10px] text-violet-700 tabular-nums dark:text-violet-400" tabindex="0" data-testid="price-multiplier" @click.stop>
                            {{ logMultiplier(l)!.short }}
                          </Badge>
                        </TooltipTrigger>
                        <TooltipContent>{{ logMultiplier(l)!.detail }}</TooltipContent>
                      </Tooltip>
                      <Badge variant="outline" class="mr-1 h-4 border-sky-500/50 px-1 text-[10px] text-sky-700 dark:text-sky-400">
                        套餐
                      </Badge>
                      <span class="text-muted-foreground">{{ money(l.quotaCharge) }}</span>
                    </TableCell>
                    <TableCell v-else class="text-right whitespace-nowrap tabular-nums">
                      <PriceTierLogBadge v-if="l.priceTier" :above="l.priceTier" class="mr-1" />
                      <Tooltip v-if="logMultiplier(l)">
                        <TooltipTrigger as-child>
                          <Badge variant="outline" class="mr-1 h-4 cursor-help border-violet-500/50 px-1 text-[10px] text-violet-700 tabular-nums dark:text-violet-400" tabindex="0" data-testid="price-multiplier" @click.stop>
                            {{ logMultiplier(l)!.short }}
                          </Badge>
                        </TooltipTrigger>
                        <TooltipContent>{{ logMultiplier(l)!.detail }}</TooltipContent>
                      </Tooltip>
                      {{ money(l.charge) }}
                    </TableCell>
                  </template>
                  <TableCell v-if="selected.has('cost')" class="text-right whitespace-nowrap tabular-nums">
                    {{ l.cost === null ? '—' : money(l.cost) }}
                  </TableCell>
                </TableRow>
                <TableRow v-if="expanded.has(l.id)" class="bg-muted/30 hover:bg-muted/30">
                  <TableCell :colspan="displayed.length + 1" class="p-0">
                    <div class="grid gap-4 p-4 text-xs whitespace-normal lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
                      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5">
                        <dt class="text-muted-foreground">
                          请求 ID
                        </dt>
                        <dd class="flex items-center gap-1 font-mono break-all">
                          {{ l.requestId }}
                          <CopyButton :value="l.requestId" label="复制请求 ID" />
                        </dd>
                        <dt class="text-muted-foreground">
                          API Key
                        </dt>
                        <dd>{{ l.keyName ?? '—' }}</dd>
                        <dt class="text-muted-foreground">
                          请求
                        </dt>
                        <dd class="flex flex-wrap items-center gap-1">
                          <Badge variant="secondary">
                            {{ INBOUND_LABELS[l.inbound] ?? l.inbound }}
                          </Badge>
                          <Badge variant="outline">
                            {{ l.stream ? '流式' : '非流式' }}
                          </Badge>
                          <Badge v-if="!selected.has('status')" variant="outline" :class="statusClass(l.statusCode)">
                            {{ l.statusCode }}
                          </Badge>
                          <span v-if="l.path" class="font-mono break-all">{{ l.method }} {{ l.path }}</span>
                          <span v-if="!selected.has('time')">{{ formatDateTime(l.startedAt) }}</span>
                        </dd>
                        <template v-if="l.model">
                          <dt class="text-muted-foreground">
                            模型
                          </dt>
                          <dd class="font-mono break-all">
                            {{ l.model }}
                            <span v-if="isFallback(l)"> → {{ l.servedModel }}</span>
                            <span v-if="l.upstreamModel && l.upstreamModel !== (l.servedModel || l.model)"> → {{ l.upstreamModel }}</span>
                          </dd>
                        </template>
                        <template v-if="!selected.has('cache') || !selected.has('tps') || !selected.has('ttft') || !selected.has('duration')">
                          <dt class="text-muted-foreground">
                            性能
                          </dt>
                          <dd class="flex flex-wrap gap-x-3 tabular-nums">
                            <span v-if="!selected.has('ttft')">TTFT {{ formatMs(l.ttftMs) }}</span>
                            <span v-if="!selected.has('duration')">耗时 {{ formatMs(l.durationMs) }}</span>
                            <span v-if="!selected.has('cache')">缓存命中率 {{ cacheLabel(l.usage) }}</span>
                            <span v-if="!selected.has('tps')">TPS {{ tpsLabel(l) }}</span>
                          </dd>
                        </template>
                        <template v-if="seeAll && !selected.has('cost') && l.cost != null">
                          <dt class="text-muted-foreground">
                            成本
                          </dt>
                          <dd>{{ money(l.cost) }}</dd>
                        </template>
                        <template v-if="l.fallbackPath?.some(a => a.requestedEffort || a.upstreamEffort)">
                          <dt class="text-muted-foreground">
                            推理设置
                          </dt>
                          <dd>
                            客户端 {{ effortLabel(l.fallbackPath[0]?.requestedEffort) }} → 上游 {{ effortLabel(l.fallbackPath.at(-1)?.upstreamEffort) }}
                          </dd>
                        </template>
                        <dt class="text-muted-foreground">
                          客户端
                        </dt>
                        <dd data-testid="client-detail">
                          <ClientBadge :client="l.client" show-version />
                          <span class="text-muted-foreground font-mono"> · {{ l.client?.id ?? 'unknown' }}</span>
                        </dd>
                        <template v-if="seeAll">
                          <dt class="text-muted-foreground">
                            用户
                          </dt>
                          <dd>{{ l.user?.displayName || '—' }} <span v-if="l.user" class="text-muted-foreground font-mono">{{ l.user.id }}</span></dd>
                        </template>
                        <dt class="text-muted-foreground">
                          Token 明细
                        </dt>
                        <dd class="tabular-nums">
                          输入（不含缓存） {{ formatNumber(l.usage.input) }} · 输出 {{ formatNumber(l.usage.output) }} · 缓存读 {{ formatNumber(l.usage.cacheRead) }} · 缓存写 {{ formatNumber(l.usage.cacheWrite) }}
                          · 推理 {{ l.fallbackPath?.at(-1)?.reasoningReported === false ? '未上报' : formatNumber(l.usage.reasoning) }}
                          <span v-if="!l.usage.reasoning && l.fallbackPath?.at(-1)?.reasoningReported == null" class="text-muted-foreground">（未知）</span>
                          <span v-if="l.usage.estimated && !audioUsageEstimated(l)" class="text-amber-700 dark:text-amber-400">（估算）</span>
                        </dd>
                        <template v-if="isImageRequest(l)">
                          <dt class="text-muted-foreground">
                            图片
                          </dt>
                          <dd class="tabular-nums" data-testid="image-usage">
                            输出图片 {{ formatNumber(imageCount(l)) }} 张 · 图片输入 {{ formatNumber(l.usage.imageInputTokens ?? 0) }} tokens
                          </dd>
                        </template>
                        <template v-if="isAudioRequest(l)">
                          <dt class="text-muted-foreground">
                            音频
                          </dt>
                          <dd class="tabular-nums" data-testid="audio-usage">
                            <template v-if="audioSeconds(l)">
                              输入音频 {{ formatAudioSeconds(audioSeconds(l)) }} ·
                            </template>
                            音频输入 {{ formatNumber(l.usage.audioInputTokens ?? 0) }} tokens · 音频输出 {{ formatNumber(l.usage.audioOutputTokens ?? 0) }} tokens
                            <template v-if="l.usage.inputCharacters">
                              · 输入字符 {{ formatNumber(l.usage.inputCharacters) }}
                            </template>
                          </dd>
                        </template>
                        <template v-if="audioUsageEstimated(l)">
                          <dt class="text-muted-foreground">
                            用量
                          </dt>
                          <dd class="text-amber-700 dark:text-amber-400" data-testid="usage-estimated-detail">
                            {{ USAGE_ESTIMATED_HINT }}。
                          </dd>
                        </template>
                        <dt class="text-muted-foreground">
                          计费
                        </dt>
                        <dd v-if="freeTier(l)">
                          <Badge variant="outline" :class="tierBadge(l)?.cls">
                            {{ tierBadge(l)?.label }}
                          </Badge> 不计费
                        </dd>
                        <dd v-else-if="l.subscriptionId" class="space-y-0.5">
                          <p>
                            <Badge variant="secondary">
                              套餐
                            </Badge> {{ money(l.quotaCharge) }}
                          </p>
                          <p class="text-muted-foreground flex items-center gap-1">
                            订阅 <span class="font-mono break-all">{{ l.subscriptionId }}</span>
                            <CopyButton :value="l.subscriptionId" label="复制订阅 ID" />
                            <RouterLink v-if="canSeeSubscriptions" :to="{ path: '/console/billing/subscriptions', query: l.user ? { userId: l.user.id } : {} }" class="text-primary hover:underline">
                              查看订阅
                            </RouterLink>
                            <RouterLink v-else-if="isOwn(l)" to="/console/billing" class="text-primary hover:underline">
                              我的订阅
                            </RouterLink>
                          </p>
                        </dd>
                        <dd v-else class="tabular-nums">
                          <Badge variant="secondary">
                            钱包
                          </Badge> <span>{{ money(l.charge) }}</span>
                        </dd>
                        <template v-if="!freeTier(l) && l.priceTier">
                          <dt class="text-muted-foreground">
                            计价档位
                          </dt>
                          <dd data-testid="price-tier-detail">
                            <Badge variant="outline">
                              {{ tierLabel(l.priceTier) }}
                            </Badge>
                          </dd>
                        </template>
                        <template v-if="!freeTier(l) && logMultiplier(l)">
                          <dt class="text-muted-foreground">
                            价格倍率
                          </dt>
                          <dd data-testid="price-multiplier-detail">
                            <Badge variant="outline" :title="logMultiplier(l)!.detail">
                              {{ logMultiplier(l)!.short }}
                            </Badge>
                          </dd>
                        </template>
                        <template v-if="isOutcome(l.affinity)">
                          <dt class="text-muted-foreground">
                            会话亲和
                          </dt>
                          <dd data-testid="affinity-detail">
                            <Badge variant="outline" :class="OUTCOME_CLASSES[l.affinity]" :title="OUTCOME_HINTS[l.affinity]">
                              {{ OUTCOME_LABELS[l.affinity] }}
                            </Badge>
                            <span class="ml-1 font-mono">{{ l.affinityRule }}</span>
                          </dd>
                        </template>
                        <template v-if="l.compatWarnings">
                          <dt class="text-muted-foreground">
                            协议转换
                          </dt>
                          <dd data-testid="compat-warnings-detail" class="flex flex-wrap gap-1">
                            <Badge v-for="(warning, index) in l.compatWarnings.split(',')" :key="index" variant="secondary" class="max-w-full font-mono break-all whitespace-normal">
                              {{ warning.trim() }}
                            </Badge>
                          </dd>
                        </template>
                        <template v-if="l.errorClass || l.errorMessage">
                          <dt class="text-muted-foreground">
                            错误
                          </dt>
                          <dd class="text-destructive break-all">
                            <Badge v-if="l.errorClass" variant="outline" :title="ERROR_CLASS_HINTS[l.errorClass]">
                              {{ l.errorClass }}
                            </Badge>
                            {{ l.errorMessage }}
                          </dd>
                        </template>
                      </dl>
                      <div class="space-y-2">
                        <div v-if="l.timing" class="space-y-2 border-b pb-3">
                          <p class="font-medium">
                            {{ l.ttftMs == null ? '截至请求结束的耗时' : '首字节耗时分解' }}
                          </p>
                          <FirstByteBreakdown :timing="l.timing" />
                        </div>
                        <p class="text-muted-foreground">
                          路由尝试（{{ l.attempts }} 次）
                        </p>
                        <ol v-if="l.fallbackPath?.length" class="space-y-1">
                          <li v-for="(a, i) in l.fallbackPath" :key="i" class="bg-background flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-1.5">
                            <span class="text-muted-foreground tabular-nums">#{{ i + 1 }}</span>
                            <Badge variant="secondary" class="max-w-full break-all whitespace-normal">
                              {{ a.channelName }}
                            </Badge>
                            <Badge v-if="a.entryNode" variant="outline" title="入口 → 执行">
                              {{ a.entryNode }} → {{ a.executionNode }}
                            </Badge>
                            <span v-if="a.upstreamEffort" class="text-muted-foreground">推理 {{ effortLabel(a.upstreamEffort) }}</span>
                            <Badge v-if="a.effortRejected" variant="outline" class="text-amber-700 dark:text-amber-400">
                              档位不支持
                            </Badge>
                            <Badge variant="outline" class="tabular-nums" :class="statusClass(a.statusCode)">
                              {{ a.statusCode || '—' }}
                            </Badge>
                            <span v-if="a.errorClass" class="font-mono">{{ a.errorClass }}</span>
                            <span class="text-muted-foreground ml-auto tabular-nums">{{ formatMs(a.durationMs) }}</span>
                            <FirstByteBreakdown v-if="a.timing && l.attempts > 1" :timing="a.timing" class="w-full border-t pt-1" />
                          </li>
                        </ol>
                        <p v-else class="text-muted-foreground">
                          <Badge variant="secondary">
                            {{ l.channelName || '—' }}
                          </Badge>
                        </p>
                      </div>
                    </div>
                  </TableCell>
                </TableRow>
              </template>
            </TableBody>
          </Table>
        </div>

        <DataPagination
          v-if="!loadError && total > 0"
          :page="page"
          :page-size="PAGE_SIZE"
          :total="total"
          :disabled="loading"
          @update:page="(p) => setQuery({ page: p })"
        />
      </CardContent>
    </Card>
  </div>
</template>

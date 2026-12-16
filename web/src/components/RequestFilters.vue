<script setup lang="ts">
import type { GatewayKey, User } from '@/lib/types'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { RotateCcw, SlidersHorizontal, UserRound } from '@lucide/vue'
import MultiSelect from '@/components/MultiSelect.vue'
import { Input } from '@/components/ui/input'
import { advancedKeys, choices, fields, filterKeys } from '@/lib/requestFilters'
import { queryStr } from '@/lib/query'
import { isOutcome, OUTCOME_LABELS, OUTCOMES } from '@/lib/affinity'
import SuggestInput from '@/components/SuggestInput.vue'
import UserPicker from '@/components/UserPicker.vue'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from '@/components/ui/select'
import { keysApi, logsApi, modelsApi } from '@/lib/endpoints'
import { useAuthStore } from '@/stores/auth'
import { useClientsStore } from '@/stores/clients'
const props = defineProps<{ stats?: boolean, resolve: () => { from: string, to: string } }>()
const ALL = 'all'
const auth = useAuthStore()
const clients = useClientsStore()
const route = useRoute()
const router = useRouter()
const seeAll = computed(() => auth.can('stats.all'))
const model = computed(() => queryStr(route.query.model))
const status = computed(() => queryStr(route.query.status) || ALL)
/** Request kind; model requests by default, so model lists and unknown endpoints stay out of the way. */
type Kind = 'model' | 'other' | 'all'
const KIND_DEFAULT = props.stats ? 'all' : 'model'
const kind = computed<Kind>(() => {
  const v = queryStr(route.query.kind)
  return v === 'model' || v === 'other' || v === 'all' ? v : KIND_DEFAULT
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
    q[k] = v === undefined || v === '' || (v === ALL && ['keyId', 'status', 'affinity', 'client', ...Object.keys(choices)].includes(k)) || (k === 'page' && v === 1) || (k === 'kind' && v === KIND_DEFAULT) ? undefined : String(v)
  void router.replace({ query: q as Record<string, string> })
}
function applyModelFilter() {
  if (modelInput.value.trim() !== model.value)
    setQuery({ model: modelInput.value.trim(), page: undefined })
}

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
    if (userPick.value.length)
      userPick.value = []
    userLabel.value = null
  }
})
function onUserPicked(u: User | null) {
  userLabel.value = u?.displayName ?? null
  userPopover.value = false
}
watch(userPick, v => setQuery({ userId: v[0], page: undefined }))


const channels = ref<{ value: string, label: string, hint: string }[]>([])
const channelError = ref(false)
const selectedChannels = computed(() => queryStr(route.query.channelId).split(',').filter(Boolean))
watch(() => [route.query.range, route.query.from, route.query.to], async (_, __, cleanup) => {
  const ctrl = new AbortController()
  cleanup(() => ctrl.abort())
  channelError.value = false
  try {
    const { items } = await logsApi.channels(props.resolve(), ctrl.signal)
    channels.value = items.map(c => ({ ...c, label: c.label || c.value, hint: c.value.slice(0, 8) }))
  }
  catch {
    if (!ctrl.signal.aborted)
      channelError.value = true
  }
}, { immediate: true })
const count = computed(() => advancedKeys.filter(k => queryStr(route.query[k])).length)
const more = ref(count.value > 0)
const hasFilters = computed(() => filterKeys.some(k => queryStr(route.query[k])))
function clearFilters() {
  modelInput.value = ''
  setQuery(Object.fromEntries([...filterKeys, 'page'].map(k => [k, undefined])))
}
function applyField(key: string, e: Event) {
  const value = (e.target as HTMLInputElement).value.trim()
  if (value !== queryStr(route.query[key]))
    setQuery({ [key]: value, page: undefined })
}
</script>

<template>
  <div class="@container min-w-0">
    <div class="filters grid grid-cols-2 items-start gap-2" :class="{ admin: seeAll }">
      <div class="range min-w-0">
        <slot />
      </div>
      <div class="min-w-0">
        <MultiSelect :model-value="selectedChannels" :options="channels" compact placeholder="搜索渠道名称或 ID" empty-label="全部渠道" @update:model-value="v => setQuery({ channelId: v.join(','), page: undefined })" />
        <div v-if="channelError" class="text-xs text-destructive">
          渠道列表加载失败
        </div>
      </div>
      <form class="model min-w-0" @submit.prevent="applyModelFilter">
        <SuggestInput v-model="modelInput" :options="modelOptions" placeholder="全部模型" clearable class="w-full" aria-label="按模型过滤" @select="applyModelFilter" @clear="applyModelFilter" @change="applyModelFilter" />
      </form>
      <Select :model-value="kind" @update:model-value="(v) => setQuery({ kind: String(v), page: undefined })">
        <SelectTrigger class="w-full min-w-0" aria-label="按请求类型过滤" data-testid="kind-filter">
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
        <SelectTrigger class="w-full min-w-0" aria-label="按状态过滤">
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
      <Popover v-if="seeAll" v-model:open="userPopover">
        <PopoverTrigger as-child>
          <Button variant="outline" class="w-full min-w-0 justify-start font-normal">
            <UserRound />
            <span class="truncate">{{ userId ? (userLabel ?? `${userId.slice(0, 8)}…`) : '全部用户' }}</span>
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" class="w-80 max-w-[calc(100vw-2rem)] gap-2">
          <Label>按用户过滤</Label>
          <UserPicker v-model="userPick" :multiple="false" @pick="onUserPicked" />
        </PopoverContent>
      </Popover>

      <div class="actions flex gap-2">
        <Button variant="outline" class="flex-1 aria-expanded:bg-muted" :aria-expanded="more" @click="more = !more">
          <SlidersHorizontal />更多筛选{{ count ? ` (${count})` : '' }}
        </Button>
        <Button :disabled="!hasFilters" variant="ghost" size="icon" aria-label="清除筛选" title="清除筛选" @click="clearFilters">
          <RotateCcw />
        </Button>
      </div>
    </div>
    <div v-if="more" class="mt-3 grid grid-cols-1 gap-2 border-t pt-3 @sm:grid-cols-2 @2xl:grid-cols-3 @4xl:grid-cols-4 @6xl:grid-cols-5">
      <Select :model-value="keyId" @update:model-value="(v) => setQuery({ keyId: String(v), page: undefined })">
        <SelectTrigger class="w-full" aria-label="按 API Key 过滤">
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
        <SelectTrigger class="w-full" aria-label="按会话亲和过滤" data-testid="affinity-filter">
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
        <SelectTrigger class="w-full" aria-label="按客户端过滤" data-testid="client-filter">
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

      <Select v-for="([label, options], key) in choices" :key="key" :model-value="queryStr(route.query[key]) || ALL" @update:model-value="v => setQuery({ [key]: String(v), page: undefined })">
        <SelectTrigger class="w-full" :aria-label="label">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem :value="ALL">
            全部{{ label }}
          </SelectItem>
          <SelectItem v-for="(text, value) in options" :key="value" :value="value">
            {{ text }}
          </SelectItem>
        </SelectContent>
      </Select>
      <div class="col-span-full grid grid-cols-subgrid gap-x-2 gap-y-3 border-t pt-3 mt-1">
        <label v-for="(label, key) in fields" :key="key" class="grid gap-1 text-xs text-muted-foreground">
          {{ label }}
          <Input :type="key.startsWith('min') || key === 'statusCode' ? 'number' : 'text'" min="0" :model-value="queryStr(route.query[key])" class="text-foreground" @change="applyField(key, $event)" @keydown.enter="applyField(key, $event)" />
        </label>
      </div>
    </div>
  </div>
</template>

<style scoped>
.filters :deep([data-slot="select-trigger"]),
.filters :deep([data-slot="input-group"]) {
  border-color: var(--border);
  background: var(--card);
}
.range:not(:has(input)) :deep([data-slot="select-trigger"]) {
  width: 100%;
}
.range:has(input),
.filters .actions {
  grid-column: 1 / -1;
}
@container (width < 30rem) {
  .filters {
    grid-template-columns: minmax(0, 7.5rem) minmax(0, 1fr);
  }
  .range :deep(:has(> input[type="datetime-local"])) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    width: 100%;
  }
}
.filters :deep([data-slot="select-value"]) {
  min-width: 0;
  display: block;
  text-overflow: ellipsis;
}
@container (min-width: 36rem) and (width < 57rem) {
  .filters {
    grid-template-columns: 7.5rem minmax(0, 1.65fr) minmax(0, 1fr) minmax(10.5rem, 1.3fr);
  }
  .filters.admin .actions {
    grid-column: auto;
  }
  .filters .model,
  .filters:not(.admin) .actions {
    grid-column: span 2;
  }
}
@container (min-width: 57rem) {
  .filters {
    grid-template-columns: 7.5rem minmax(0, 1.4fr) minmax(0, 1fr) 8rem 8rem auto;
  }
  .filters.admin {
    grid-template-columns: 7rem minmax(0, 1.5fr) minmax(0, 1.2fr) 7rem 7.5rem minmax(0, 1fr) auto;
  }
  .filters .actions {
    grid-column: auto;
  }
  .filters:has(input[type="datetime-local"]) {
    grid-template-columns: minmax(0, 1.5fr) minmax(0, 1.2fr) 7rem 8rem auto;
  }
  .filters.admin:has(input[type="datetime-local"]) {
    grid-template-columns: minmax(0, 1.5fr) minmax(0, 1.2fr) 7rem 8rem minmax(0, 1fr) auto;
  }
}
</style>

<script setup lang="ts">
import type { FilterOption } from '@/components/filters/FilterSelect.vue'
import type { GatewayKey } from '@/lib/types'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ListFilter } from '@lucide/vue'
import FilterBar from '@/components/filters/FilterBar.vue'
import FilterSelect from '@/components/filters/FilterSelect.vue'
import FilterText from '@/components/filters/FilterText.vue'
import FilterUser from '@/components/filters/FilterUser.vue'
import { Button } from '@/components/ui/button'
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { OUTCOME_LABELS, OUTCOMES } from '@/lib/affinity'
import { keysApi, logsApi, modelsApi } from '@/lib/endpoints'
import { queryStr } from '@/lib/query'
import { advancedKeys, choices, fields, filterKeys } from '@/lib/requestFilters'
import { useAuthStore } from '@/stores/auth'
import { useClientsStore } from '@/stores/clients'

/**
 * Filters of request logs and statistics, kept in the URL. The common ones are always in
 * view; every other one is added from 「更多」 and becomes a pill like the rest.
 */
const props = defineProps<{ stats?: boolean, resolve: () => { from: string, to: string } }>()
const auth = useAuthStore()
const clients = useClientsStore()
const route = useRoute()
const router = useRouter()
const seeAll = computed(() => auth.can('stats.all'))
/** Model requests by default in logs, so model lists and unknown endpoints stay out of the way. */
const KIND_DEFAULT = props.stats ? 'all' : 'model'

const get = (key: string) => queryStr(route.query[key])
function set(key: string, value: string | string[]) {
  const v = Array.isArray(value) ? value.join(',') : value
  void router.replace({ query: { ...route.query, [key]: v || undefined, page: undefined } })
}

const modelOptions = ref<FilterOption[]>([])
const keys = ref<GatewayKey[]>([])
onMounted(async () => {
  void clients.ensureLoaded()
  const [m, k] = await Promise.allSettled([modelsApi.list(), auth.can('keys.own') ? keysApi.list() : Promise.resolve({ items: [] as GatewayKey[] })])
  if (m.status === 'fulfilled')
    modelOptions.value = m.value.items.map(e => ({ value: e.model, label: e.model }))
  if (k.status === 'fulfilled')
    keys.value = k.value.items
})

const channels = ref<FilterOption[]>([])
const channelError = ref(false)
watch(() => [route.query.range, route.query.from, route.query.to], async (_, __, cleanup) => {
  const ctrl = new AbortController()
  cleanup(() => ctrl.abort())
  channelError.value = false
  try {
    const { items } = await logsApi.channels(props.resolve(), ctrl.signal)
    channels.value = items.map(c => ({ value: c.value, label: c.label || c.value, hint: c.value.slice(0, 8) }))
  }
  catch {
    if (!ctrl.signal.aborted)
      channelError.value = true
  }
}, { immediate: true })
const channelIds = computed(() => get('channelId').split(',').filter(Boolean))

const STATUS: FilterOption[] = [
  { value: 'success', label: '成功' },
  { value: 'rejected', label: '请求拒绝', hint: '4xx' },
  { value: 'error', label: '服务失败', hint: '5xx' },
]
const KIND: FilterOption[] = [
  { value: 'model', label: '模型请求' },
  { value: 'other', label: '其他请求', hint: '模型列表、账户查询等' },
  { value: 'all', label: '全部请求' },
]

// ---------- filters behind 「更多」 ----------
interface Extra { key: string, label: string, group: string, options?: FilterOption[] }
const extras = computed<Extra[]>(() => [
  { key: 'keyId', label: 'API Key', group: '来源', options: keys.value.map(k => ({ value: k.id, label: k.name })) },
  { key: 'client', label: '客户端', group: '来源', options: clients.groups.flatMap(g => g.items.map(c => ({ value: c.id, label: c.name, group: g.label }))) },
  { key: 'affinity', label: '会话亲和', group: '来源', options: [{ value: 'any', label: '亲和生效' }, ...OUTCOMES.map(o => ({ value: o as string, label: OUTCOME_LABELS[o] }))] },
  ...Object.entries(choices).map(([key, [label, options]]) => ({ key, label, group: '请求', options: Object.entries(options).map(([value, text]) => ({ value, label: text })) })),
  ...Object.entries(fields).map(([key, label]) => ({ key, label, group: key.startsWith('min') ? '最低值' : '精确匹配' })),
])
const extraGroups = computed(() => [...new Set(extras.value.map(e => e.group))]
  .map(name => ({ name, items: extras.value.filter(e => e.group === name) })))
/** Just added from the menu and not filled in yet. */
const adding = ref('')
const shown = computed(() => extras.value.filter(e => e.key === adding.value || get(e.key)))
const menuOpen = ref(false)
let picked = ''
function add(key: string) {
  picked = key
  menuOpen.value = false
}
/** The menu is gone: hand focus to the new pill's editor instead of back to the button. */
function onMenuClosed(e: Event) {
  if (!picked)
    return
  e.preventDefault()
  adding.value = picked
  picked = ''
}

const active = computed(() => filterKeys.some(k => get(k)))
const extraCount = computed(() => advancedKeys.filter(k => get(k)).length)
function clear() {
  adding.value = ''
  void router.replace({ query: { ...route.query, ...Object.fromEntries([...filterKeys, 'page'].map(k => [k, undefined])) } })
}
</script>

<template>
  <div class="min-w-0 space-y-2">
    <FilterBar :active="active" @clear="clear">
      <slot />
      <FilterSelect label="模型" :model-value="get('model')" :options="modelOptions" allow-custom @update:model-value="v => set('model', v)" />
      <FilterSelect label="渠道" :model-value="channelIds" :options="channels" @update:model-value="v => set('channelId', v)" />
      <FilterSelect label="状态" :model-value="get('status')" :options="STATUS" @update:model-value="v => set('status', v)" />
      <FilterSelect label="类型" :model-value="get('kind') || KIND_DEFAULT" :none="KIND_DEFAULT" :options="KIND" data-testid="kind-filter" @update:model-value="v => set('kind', v === KIND_DEFAULT ? '' : v)" />
      <FilterUser v-if="seeAll" :model-value="get('userId')" @update:model-value="v => set('userId', v)" />
      <template v-for="e in shown" :key="e.key">
        <FilterSelect v-if="e.options" :label="e.label" :model-value="get(e.key)" :options="e.options" :default-open="adding === e.key" @update:model-value="v => set(e.key, v)" @closed="adding = ''" />
        <FilterText v-else :label="e.label" :model-value="get(e.key)" :number="e.key.startsWith('min') || e.key === 'statusCode'" :default-open="adding === e.key" @update:model-value="v => set(e.key, v)" @closed="adding = ''" />
      </template>
      <Popover v-model:open="menuOpen">
        <PopoverTrigger as-child>
          <Button variant="ghost" size="sm" class="text-muted-foreground rounded-full" :aria-label="extraCount ? `更多筛选，已用 ${extraCount} 项` : '更多筛选'">
            <ListFilter />
            更多
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start" class="w-60 gap-0 p-0" @close-auto-focus="onMenuClosed">
          <Command class="bg-transparent" :model-value="''">
            <CommandInput placeholder="添加筛选条件" />
            <CommandList class="max-h-80">
              <CommandGroup v-for="g in extraGroups" :key="g.name" :heading="g.name">
                <CommandItem v-for="e in g.items" :key="e.key" :value="e.key" class="[&>svg:last-child]:hidden" :disabled="!!get(e.key)" @select.prevent="add(e.key)">
                  {{ e.label }}
                </CommandItem>
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </FilterBar>
    <p v-if="channelError" class="text-destructive text-xs" role="alert">
      渠道列表加载失败，请刷新后重试。
    </p>
  </div>
</template>

<script setup lang="ts">
import type { CurrencyInfo } from '@/lib/money'
import type { PlazaFilters, PlazaSort, SourceFilter } from '@/lib/plaza'
import type { ModelCapability, PlazaModel } from '@/lib/types'
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { ArrowUpDown, Boxes, SearchX } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import { Button } from '@/components/ui/button'
import FilterBar from '@/components/filters/FilterBar.vue'
import FilterSelect from '@/components/filters/FilterSelect.vue'
import { queryStr } from '@/lib/query'
import { Skeleton } from '@/components/ui/skeleton'
import {
  CAPABILITIES,
  EMPTY_FILTERS,
  filterPlaza,
  hasActiveFilters,
  isMyPlazaModel,
  PROTOCOL_DESCRIPTIONS,
  protocolsOf,
  SORT_LABELS,
  SOURCE_FILTER_LABELS,
  sortPlaza,
  vendorsOf,
} from '@/lib/plaza'
import { usePlazaHealth } from '@/composables/usePlazaHealth'
import HealthLegend from './HealthLegend.vue'
import PlazaModelCard from './PlazaModelCard.vue'
import PlazaModelSheet from './PlazaModelSheet.vue'

/**
 * Searchable, filterable model catalog shared by the public `/models` page, the
 * console "模型广场" (`mode="platform"`) and "我的模型" (`mode="mine"`, adds the
 * source filter and per-model tier / billing badges).
 */
const props = withDefaults(defineProps<{
  items: PlazaModel[]
  loading?: boolean
  error?: unknown
  currency: CurrencyInfo | null
  mode?: 'platform' | 'mine'
  /** Empty state when the catalog itself has no models (not caused by filters). */
  emptyTitle?: string
  emptyDescription?: string
}>(), {
  loading: false,
  error: undefined,
  mode: 'platform',
  emptyTitle: '暂无模型',
  emptyDescription: undefined,
})
defineEmits<{ retry: [] }>()

const route = useRoute()
const filters = ref<PlazaFilters>({ ...EMPTY_FILTERS, capabilities: [], q: queryStr(route.query.q) })
watch(() => route.query.q, v => (filters.value.q = queryStr(v)))
const sort = ref<PlazaSort>('default')

const vendors = computed(() => vendorsOf(props.items))
const protocols = computed(() => protocolsOf(props.items))
const protocolOptions = computed(() => protocols.value.map(p => ({ value: p as string, label: PROTOCOL_DESCRIPTIONS[p]?.replace(/（.*）$/, '') ?? p })))
const visible = computed(() => sortPlaza(filterPlaza(props.items, filters.value), sort.value))
const filtered = computed(() => hasActiveFilters(filters.value))

const sourceCounts = computed<Record<SourceFilter, number>>(() => {
  const out = { all: props.items.length, own: 0, shared: 0, platform: 0 }
  for (const m of props.items) {
    if (!isMyPlazaModel(m))
      continue
    for (const t of ['own', 'shared', 'platform'] as const) {
      if (m.sources[t] > 0)
        out[t]++
    }
  }
  return out
})

function clearFilters() {
  filters.value = { ...EMPTY_FILTERS, capabilities: [] }
}
function onSort(v: unknown) {
  if (v === 'default' || v === 'price' || v === 'context')
    sort.value = v
}

// Health is about platform channels: models without one have none to show.
const { health, byModel: healthByModel, load: loadHealth } = usePlazaHealth()
const healthOf = (m: PlazaModel) => (health.value?.from && !(isMyPlazaModel(m) && m.sources.platform === 0) ? healthByModel.value.get(m.model) : undefined)
const showLegend = computed(() => visible.value.some(healthOf))
// "刷新" reloads the catalog; the health follows.
watch(() => props.loading, (now) => {
  if (now && props.items.length)
    void loadHealth()
})

const wide = useMediaQuery('(min-width: 640px)')

// ---------- detail sheet ----------
const sheetOpen = ref(false)
const selected = ref<PlazaModel | null>(null)
function openModel(m: PlazaModel) {
  selected.value = m
  sheetOpen.value = true
}
</script>

<template>
  <div class="space-y-4" data-testid="plaza-catalog">
    <!-- Source (我的模型) -->
    <div v-if="mode === 'mine'" class="bg-muted inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-lg p-0.5" role="radiogroup" aria-label="按来源过滤" data-testid="source-filter">
      <button
        v-for="s in (['all', 'own', 'shared', 'platform'] as const)"
        :key="s"
        type="button"
        role="radio"
        :aria-checked="filters.source === s"
        class="focus-visible:ring-ring/50 flex h-8 shrink-0 items-center gap-1.5 rounded-md px-3 text-sm whitespace-nowrap outline-none focus-visible:ring-3"
        :class="filters.source === s ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'"
        :data-value="s"
        @click="filters.source = s"
      >
        {{ s === 'all' ? '全部' : SOURCE_FILTER_LABELS[s] }}
        <span class="text-muted-foreground text-xs tabular-nums">{{ sourceCounts[s] }}</span>
      </button>
    </div>

    <FilterBar v-model:search="filters.q" placeholder="搜索模型、厂商或标签" :active="filtered" data-testid="plaza-toolbar" @clear="clearFilters">
      <FilterSelect v-model="filters.vendor" label="厂商" :options="vendors.map(v => ({ value: v, label: v }))" data-testid="vendor-filter" />
      <FilterSelect label="能力" :model-value="filters.capabilities" :options="CAPABILITIES.map(c => ({ value: c.key, label: c.label }))" data-testid="capability-filter" @update:model-value="v => (filters.capabilities = v as ModelCapability[])" />
      <FilterSelect v-model="filters.protocol" label="协议" :options="protocolOptions" data-testid="protocol-filter" />
      <Button
        variant="outline" size="sm" class="rounded-full font-normal" :class="filters.coveredOnly ? 'border-action/40 bg-action/7' : 'border-dashed'"
        :aria-pressed="filters.coveredOnly" data-testid="covered-only" @click="filters.coveredOnly = !filters.coveredOnly"
      >
        套餐可用
      </Button>
      <template #end>
        <span v-if="!loading || items.length" class="text-muted-foreground text-sm tabular-nums" data-testid="plaza-count">{{ filtered ? `${visible.length} / ${items.length}` : items.length }} 个</span>
        <FilterSelect label="排序" :icon="ArrowUpDown" required :model-value="sort" :options="Object.entries(SORT_LABELS).map(([value, label]) => ({ value, label }))" data-testid="plaza-sort" @update:model-value="onSort" />
      </template>
    </FilterBar>

    <ErrorState v-if="error" :error="error" @retry="$emit('retry')" />

    <!-- Loading -->
    <div v-else-if="loading && items.length === 0" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-busy="true" aria-label="加载中" data-testid="plaza-skeleton">
      <div v-for="i in 6" :key="i" class="space-y-3 rounded-xl border p-4">
        <div class="flex items-start gap-3">
          <Skeleton class="size-10 rounded-lg" />
          <div class="flex-1 space-y-2">
            <Skeleton class="h-4 w-2/3" />
            <Skeleton class="h-3 w-1/2" />
          </div>
        </div>
        <Skeleton class="h-3 w-3/4" />
        <div class="flex gap-1">
          <Skeleton class="h-5 w-12 rounded-full" />
          <Skeleton class="h-5 w-16 rounded-full" />
        </div>
        <Skeleton class="h-10 w-full" />
      </div>
    </div>

    <!-- Empty -->
    <EmptyState
      v-else-if="visible.length === 0"
      :icon="filtered ? SearchX : Boxes"
      :title="filtered ? '没有匹配的模型' : emptyTitle"
      :description="filtered ? '换个关键词，或清除过滤条件。' : emptyDescription"
      data-testid="plaza-empty"
    >
      <Button v-if="filtered" variant="outline" size="sm" @click="clearFilters">
        清除过滤
      </Button>
      <slot v-else name="empty" />
    </EmptyState>

    <!-- Grid (wide) / list (phones) -->
    <template v-else>
      <HealthLegend v-if="showLegend" />
      <ul v-if="wide" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" :class="loading ? 'opacity-60 transition-opacity' : ''" data-testid="plaza-grid">
        <li v-for="m in visible" :key="m.model" class="flex min-w-0">
          <PlazaModelCard :model="m" :currency="currency" :model-health="healthOf(m)" :health="health" class="flex-1" @open="openModel(m)" />
        </li>
      </ul>
      <ul v-else class="divide-y border-y" :class="loading ? 'opacity-60 transition-opacity' : ''" data-testid="plaza-list">
        <li v-for="m in visible" :key="m.model">
          <PlazaModelCard :model="m" :currency="currency" :model-health="healthOf(m)" :health="health" layout="row" @open="openModel(m)" />
        </li>
      </ul>
    </template>

    <PlazaModelSheet v-model:open="sheetOpen" :model="selected" :currency="currency" :model-health="selected ? healthOf(selected) : undefined" :health="health" />
  </div>
</template>

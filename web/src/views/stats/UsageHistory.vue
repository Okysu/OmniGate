<script setup lang="ts">
/** Accumulated usage. It includes days whose detailed logs were already cleaned up. */
import type { UsageHistory } from '@/lib/types'
import { computed, defineAsyncComponent, onBeforeUnmount, ref, watch } from 'vue'
import { Users } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import FilterPill from '@/components/filters/FilterPill.vue'
import StatStrip from '@/components/StatStrip.vue'
import StatTile from '@/components/StatTile.vue'
import UserPicker from '@/components/UserPicker.vue'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useCurrency } from '@/composables/useCurrency'
import { logsApi } from '@/lib/endpoints'
import { formatCompact, formatNumber, formatPercent } from '@/lib/format'
import { isAbortError } from '@/lib/query'
import { periodStart, USAGE_PERIODS, usageSeries, type UsagePeriod } from '@/lib/usage'
import { useAuthStore } from '@/stores/auth'

const ColumnChart = defineAsyncComponent(() => import('@/components/charts/ColumnChart.vue'))
const auth = useAuthStore()
const { money } = useCurrency()
const period = ref<UsagePeriod>('year')
const users = ref<string[]>([])
const userOpen = ref(false)
const userName = ref('')
const data = ref<UsageHistory | null>(null)
const loading = ref(false)
const error = ref<unknown>(null)
let controller: AbortController | null = null

async function load() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  loading.value = true
  error.value = null
  try {
    data.value = await logsApi.usage({ from: periodStart(period.value), userId: users.value[0] }, ctrl.signal)
  }
  catch (err) {
    if (!isAbortError(err))
      error.value = err
  }
  finally {
    if (controller === ctrl)
      loading.value = false
  }
}
watch([period, users], load, { immediate: true })
onBeforeUnmount(() => controller?.abort())
defineExpose({ load })

const totals = computed(() => data.value?.totals)
const points = computed(() => (data.value ? usageSeries(data.value.daily, data.value.from || undefined) : []))
const series = computed(() => [
  { key: 'cache', label: '缓存读取', color: 'aqua' as const, values: points.value.map(p => p.cache) },
  { key: 'input', label: '输入', color: 'blue' as const, values: points.value.map(p => p.input) },
  { key: 'output', label: '输出', color: 'orange' as const, values: points.value.map(p => p.output) },
])
const tables = computed(() => data.value
  ? [
      { title: '按模型', head: '模型', rows: data.value.byModel.map(m => ({ ...m, id: m.model, name: m.model || '未指定模型' })) },
      { title: '按 API Key', head: 'API Key', rows: data.value.byKey.map(k => ({ ...k, id: k.keyId ?? '', name: k.keyName ?? (k.keyId ? `已删除 · ${k.keyId.slice(0, 8)}` : '未使用 Key') })) },
    ]
  : [])
const empty = computed(() => !!data.value && !data.value.totals.requests)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center gap-2">
      <Tabs v-model="period">
        <TabsList>
          <TabsTrigger v-for="(label, id) in USAGE_PERIODS" :key="id" :value="id">
            {{ label }}
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <FilterPill
        v-if="auth.can('stats.all')" v-model:open="userOpen" label="用户" :value="users.length ? userName || users[0]!.slice(0, 8) : ''" :icon="Users" content-class="w-80 p-3"
        @clear="users = []"
      >
        <UserPicker v-model="users" :multiple="false" @pick="u => { userName = u?.displayName ?? ''; userOpen = false }" />
      </FilterPill>
    </div>
    <p class="text-muted-foreground text-sm">
      统计模型请求。请求日志按保留天数清理后，这里的数字仍会保留。日期按 UTC 聚合。
    </p>
    <ErrorState v-if="error" :error="error" @retry="load" />
    <EmptyState v-else-if="empty" title="暂无用量" description="所选时间内没有模型请求。" />
    <template v-else>
      <StatStrip columns="grid-cols-2 md:grid-cols-3 xl:grid-cols-6">
        <StatTile label="总 Token" :value="formatCompact(totals?.totalTokens)" :title="formatNumber(totals?.totalTokens)" :loading="!totals" />
        <StatTile label="请求数" :value="formatNumber(totals?.requests)" :hint="totals ? `4xx ${formatNumber(totals.rejected)} · 5xx ${formatNumber(totals.errors)}` : undefined" :loading="!totals" />
        <StatTile label="输入" :value="formatCompact(totals?.inputTokens)" :title="formatNumber(totals?.inputTokens)" hint="不含缓存" :loading="!totals" />
        <StatTile label="缓存读取" :value="formatCompact(totals?.cacheReadTokens)" :title="formatNumber(totals?.cacheReadTokens)" :hint="totals ? `命中率 ${totals.cacheHitRate == null ? '—' : formatPercent(totals.cacheHitRate)} · 写入 ${formatCompact(totals.cacheWriteTokens)}` : undefined" :loading="!totals" />
        <StatTile label="输出" :value="formatCompact(totals?.outputTokens)" :title="formatNumber(totals?.outputTokens)" :hint="totals?.reasoningTokens ? `含推理 ${formatCompact(totals.reasoningTokens)}` : undefined" :loading="!totals" />
        <StatTile label="余额消费" :value="money(totals?.charge)" :hint="totals ? `套餐用量 ${money(totals.quotaCharge)}${totals.cost == null ? '' : ` · 上游成本 ${money(totals.cost)}`}` : undefined" :loading="!totals" />
      </StatStrip>
      <Card>
        <CardHeader>
          <CardTitle class="text-base">
            Token 用量
          </CardTitle>
          <CardDescription>{{ points[0]?.label.length === 7 ? '每月合计' : '每日合计' }}</CardDescription>
        </CardHeader>
        <CardContent>
          <Skeleton v-if="!data" class="h-56 w-full" />
          <ColumnChart v-else chart-label="Token 用量柱状图" :categories="points.map(p => p.label)" :category-label="c => c.length === 7 ? c : c.slice(5)" :series="series" stacked :format-value="n => formatNumber(n)" />
        </CardContent>
      </Card>
      <Card v-for="t in tables" :key="t.title">
        <CardHeader>
          <CardTitle class="text-base">
            {{ t.title }}
          </CardTitle>
          <CardDescription v-if="t.rows.length >= 100">
            Token 用量前 100
          </CardDescription>
        </CardHeader>
        <CardContent class="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t.head }}</TableHead>
                <TableHead v-for="h in ['请求', '输入', '缓存读取', '缓存写入', '输出', '缓存命中', '余额消费', '套餐用量']" :key="h" class="text-right">
                  {{ h }}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="row in t.rows" :key="row.id">
                <TableCell class="max-w-56 truncate" :title="row.name">
                  {{ row.name }}
                </TableCell>
                <TableCell class="text-right tabular-nums">
                  {{ formatNumber(row.requests) }}
                </TableCell>
                <TableCell v-for="(n, i) in [row.inputTokens, row.cacheReadTokens, row.cacheWriteTokens, row.outputTokens]" :key="i" class="text-right tabular-nums" :title="formatNumber(n)">
                  {{ formatCompact(n) }}
                </TableCell>
                <TableCell class="text-right tabular-nums">
                  {{ row.cacheHitRate == null ? '—' : formatPercent(row.cacheHitRate) }}
                </TableCell>
                <TableCell class="text-right tabular-nums">
                  {{ money(row.charge) }}
                </TableCell>
                <TableCell class="text-right tabular-nums">
                  {{ money(row.quotaCharge) }}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </template>
  </div>
</template>

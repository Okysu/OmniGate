<script setup lang="ts">
import RequestFilters from '@/components/RequestFilters.vue'
import { requestFilters } from '@/lib/requestFilters'
import type { ColumnSeries } from '@/components/charts/ColumnChart.vue'
import type { StatsSummary } from '@/lib/types'
import { computed, defineAsyncComponent, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { RefreshCw } from '@lucide/vue'
import ClientBadge from '@/components/ClientBadge.vue'
import EmptyState from '@/components/EmptyState.vue'
import ErrorState from '@/components/ErrorState.vue'
import PageHeader from '@/components/PageHeader.vue'
import StatStrip from '@/components/StatStrip.vue'
import StatTile from '@/components/StatTile.vue'
import TimeRangePicker from '@/components/TimeRangePicker.vue'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import UsageHistory from './UsageHistory.vue'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useCurrency } from '@/composables/useCurrency'
import { useRangeQuery } from '@/composables/useRangeQuery'
import { logsApi } from '@/lib/endpoints'
import { formatCompact, formatMs, formatNumber, formatPercent } from '@/lib/format'
import { isAbortError } from '@/lib/query'
import { cacheHitRate, errorRate, fillDaily, shortDate } from '@/lib/stats'
import { affinityHitRate, OUTCOME_LABELS, OUTCOMES } from '@/lib/affinity'
import { CACHE_RATE_LOW, CACHE_RATE_MIN_PROMPT, CACHE_RATE_WARN, CACHE_TONE_CLASSES, cacheRateTone } from '@/lib/clients'
import { useAuthStore } from '@/stores/auth'
import { useClientsStore } from '@/stores/clients'

const ColumnChart = defineAsyncComponent(() => import('@/components/charts/ColumnChart.vue'))

const auth = useAuthStore()
const clients = useClientsStore()
void clients.ensureLoaded()
const route = useRoute()

const { money } = useCurrency()

const seeAll = computed(() => auth.can('stats.all'))
const range = useRangeQuery('7d', ['24h', '7d', '30d', 'custom'])

const data = ref<StatsSummary | null>(null)
const loading = ref(false)
const loadError = ref<unknown>(null)
let controller: AbortController | null = null

const router = useRouter()
const usage = useTemplateRef('usage')
const tab = computed({
  get: () => (route.query.tab === 'usage' ? 'usage' : 'requests'),
  set: v => void router.replace({ query: { ...route.query, tab: v === 'usage' ? v : undefined } }),
})

async function load() {
  if (tab.value === 'usage') {
    void usage.value?.load()
    return
  }
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  loading.value = true
  loadError.value = null
  try {
    const { from, to } = range.resolve()
    data.value = await logsApi.summary({ from, to, ...requestFilters(route.query, true) }, ctrl.signal)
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
watch(() => route.query, load, { immediate: true })
onBeforeUnmount(() => controller?.abort())



const totals = computed(() => data.value?.totals ?? null)
const daily = computed(() => (data.value ? fillDaily(data.value.daily, data.value.from, data.value.to) : []))
const categories = computed(() => daily.value.map(d => d.date))

const requestSeries = computed<ColumnSeries[]>(() => [
  { key: 'success', label: '成功', color: 'blue', values: daily.value.map(d => d.requests - d.errors - (d.rejected ?? 0)) },
  { key: 'rejected', label: '请求拒绝（4xx）', color: 'orange', values: daily.value.map(d => d.rejected ?? 0) },
  { key: 'errors', label: '服务失败（5xx）', color: 'red', values: daily.value.map(d => d.errors) },
])
const tokenSeries = computed<ColumnSeries[]>(() => [
  { key: 'input', label: '输入 Tokens', color: 'blue', values: daily.value.map(d => d.inputTokens) },
  { key: 'output', label: '输出 Tokens', color: 'orange', values: daily.value.map(d => d.outputTokens) },
])
const showDailyTable = ref(false)

// phase12 §5: prompt cache hits; §4: session affinity outcomes.
const cacheRate = computed(() => (totals.value ? cacheHitRate(totals.value) : null))
const cacheHint = computed(() => {
  const t = totals.value
  if (!t || t.cacheReadTokens == null)
    return undefined
  return `缓存读 ${formatCompact(t.cacheReadTokens)} / 输入 ${formatCompact(t.inputTokens)}`
})
const affinityCounts = computed(() => data.value?.affinity ?? {})
const affinityTotal = computed(() => Object.values(affinityCounts.value).reduce((a, b) => a + (b ?? 0), 0))
const affinityRate = computed(() => affinityHitRate(data.value?.affinity))
const affinityHint = computed(() => OUTCOMES.filter(o => affinityCounts.value[o]).map(o => `${OUTCOME_LABELS[o]} ${formatNumber(affinityCounts.value[o])}`).join(' · ') || undefined)
// phase13 §4: per detected client (absent on older backends).
const byClient = computed(() => data.value?.byClient)
const cacheLegend = `缓存命中率低于 ${Math.round(CACHE_RATE_LOW * 100)}% 标红、低于 ${Math.round(CACHE_RATE_WARN * 100)}% 标黄（输入少于 ${formatCompact(CACHE_RATE_MIN_PROMPT)} Token 的不标记）`
const hasChannelCache = computed(() => data.value?.byChannel.some(c => c.cacheReadTokens !== undefined) ?? false)

const latencyHint = computed(() => {
  const t = totals.value
  if (!t || t.latencyP50Ms == null)
    return undefined
  return `P50 ${formatMs(t.latencyP50Ms)} · P99 ${formatMs(t.latencyP99Ms)}`
})
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="统计" :description="seeAll ? '请求量、服务失败率、延迟与费用（全部用户，可按用户筛选）。日期按 UTC 聚合。' : '你的请求量、服务失败率、延迟与费用。日期按 UTC 聚合。'">
      <template #actions>
        <Button variant="outline" size="sm" :disabled="loading" @click="load">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
          刷新
        </Button>
      </template>
    </PageHeader>

    <Tabs v-model="tab">
      <TabsList>
        <TabsTrigger value="requests">
          请求分析
        </TabsTrigger>
        <TabsTrigger value="usage">
          累计用量
        </TabsTrigger>
      </TabsList>
    </Tabs>
    <UsageHistory v-if="tab === 'usage'" ref="usage" />
    <template v-else>
      <RequestFilters :resolve="range.resolve" stats>
        <TimeRangePicker
          v-model:preset="range.preset.value"
          :presets="['24h', '7d', '30d', 'custom']"
          :custom-from="range.customFromLocal.value"
          :custom-to="range.customToLocal.value"
          @apply="range.applyCustom"
        />
      </RequestFilters>

      <ErrorState v-if="loadError" :error="loadError" @retry="load" />
      <template v-else>
        <StatStrip columns="grid-cols-2 md:grid-cols-3 xl:grid-cols-5">
          <StatTile label="请求数" :value="formatNumber(totals?.requests)" :hint="totals ? `4xx 拒绝 ${formatNumber(totals.rejected ?? 0)} · 5xx 失败 ${formatNumber(totals.errors)}` : undefined" :loading="loading && !totals" />
          <StatTile label="服务失败率" hint="仅统计 5xx，占全部请求的比例" :value="totals && totals.requests > 0 ? formatPercent(totals.errors / totals.requests) : '—'" :loading="loading && !totals" />
          <StatTile label="延迟 P95" :value="formatMs(totals?.latencyP95Ms)" :hint="latencyHint" :loading="loading && !totals" />
          <StatTile label="TTFT P95" :value="formatMs(totals?.ttftP95Ms)" :hint="`P50 ${formatMs(totals?.ttftP50Ms)}`" :loading="loading && !totals" />
          <StatTile label="TPS P95" :value="totals?.tpsP95?.toFixed(1) ?? '—'" hint="tok/s · 非流式按总耗时估算" :loading="loading && !totals" />
          <StatTile label="输入 Tokens" :value="formatCompact(totals?.inputTokens)" :title="formatNumber(totals?.inputTokens)" hint="含缓存读写" :loading="loading && !totals" />
          <StatTile label="输出 Tokens" :value="formatCompact(totals?.outputTokens)" :title="formatNumber(totals?.outputTokens)" :loading="loading && !totals" />
          <StatTile label="收费" :value="money(totals?.charge)" :loading="loading && !totals" />
          <StatTile v-if="totals?.cost != null" label="上游成本" :value="money(totals.cost)" :loading="loading && !totals" />
          <StatTile
            v-if="!totals || totals.cacheReadTokens !== undefined"
            label="提示词缓存命中率"
            :value="cacheRate == null ? '—' : formatPercent(cacheRate)"
            :hint="cacheHint"
            title="缓存读取 Token ÷ 输入 Token（含缓存读写）"
            :loading="loading && !totals"
            data-testid="stat-cache-hit"
          />
          <StatTile
            v-if="affinityTotal > 0"
            label="会话亲和命中"
            :value="affinityRate == null ? '—' : formatPercent(affinityRate)"
            :hint="affinityHint"
            title="已绑定的会话中，由绑定渠道处理的请求占比"
            :loading="loading && !totals"
            data-testid="stat-affinity"
          />
        </StatStrip>

        <div class="grid gap-4 xl:grid-cols-2">
          <Card>
            <CardHeader>
              <CardTitle class="text-base">
                每日请求
              </CardTitle>
              <CardDescription>成功与失败请求数（UTC 日期）</CardDescription>
            </CardHeader>
            <CardContent>
              <Skeleton v-if="loading && !data" class="h-56 w-full" />
              <EmptyState v-else-if="!totals?.requests" title="暂无数据" description="所选时间范围内没有请求。" />
              <ColumnChart
                v-else
                chart-label="每日请求数柱状图"
                :categories="categories"
                :category-label="shortDate"
                :series="requestSeries"
                stacked
              />
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle class="text-base">
                每日 Tokens
              </CardTitle>
              <CardDescription>输入（含缓存）与输出 Token 数（UTC 日期）</CardDescription>
            </CardHeader>
            <CardContent>
              <Skeleton v-if="loading && !data" class="h-56 w-full" />
              <EmptyState v-else-if="!totals?.requests" title="暂无数据" description="所选时间范围内没有请求。" />
              <ColumnChart
                v-else
                chart-label="每日 Token 数柱状图"
                :categories="categories"
                :category-label="shortDate"
                :series="tokenSeries"
                :format-value="(n: number) => formatNumber(n)"
              />
            </CardContent>
          </Card>
        </div>

        <Card v-if="totals?.requests">
          <CardHeader>
            <div class="flex items-center justify-between gap-2">
              <CardTitle class="text-base">
                每日明细
              </CardTitle>
              <Button variant="ghost" size="sm" @click="showDailyTable = !showDailyTable">
                {{ showDailyTable ? '收起' : '查看数据表' }}
              </Button>
            </div>
          </CardHeader>
          <CardContent v-if="showDailyTable" class="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>日期（UTC）</TableHead>
                  <TableHead class="text-right">
                    请求
                  </TableHead>
                  <TableHead class="text-right">
                    请求拒绝（4xx）
                  </TableHead>
                  <TableHead class="text-right">
                    服务失败（5xx）
                  </TableHead>
                  <TableHead class="text-right">
                    输入 Tokens
                  </TableHead>
                  <TableHead class="text-right">
                    输出 Tokens
                  </TableHead>
                  <TableHead class="text-right">
                    收费
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="d in daily" :key="d.date">
                  <TableCell class="tabular-nums">
                    {{ d.date }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatNumber(d.requests) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums text-warning">
                    {{ formatNumber(d.rejected ?? 0) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatNumber(d.errors) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatNumber(d.inputTokens) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatNumber(d.outputTokens) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ money(d.charge) }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CardContent>
        </Card>

        <div class="grid gap-4 xl:grid-cols-2">
          <Card>
            <CardHeader>
              <CardTitle class="text-base">
                按模型
              </CardTitle>
              <CardDescription>请求量前 50 的模型</CardDescription>
            </CardHeader>
            <CardContent class="overflow-x-auto">
              <Skeleton v-if="loading && !data" class="h-32 w-full" />
              <p v-else-if="!data?.byModel.length" class="text-muted-foreground py-6 text-center text-sm">
                暂无数据
              </p>
              <Table v-else>
                <TableHeader>
                  <TableRow>
                    <TableHead>模型</TableHead>
                    <TableHead class="text-right">
                      请求
                    </TableHead>
                    <TableHead class="text-right">
                      请求拒绝（4xx）
                    </TableHead>
                    <TableHead class="text-right">
                      失败率（5xx）
                    </TableHead>
                    <TableHead class="text-right">
                      输入 / 输出
                    </TableHead>
                    <TableHead class="text-right">
                      收费
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="m in data.byModel" :key="m.model">
                    <TableCell class="max-w-48 truncate font-mono text-xs">
                      {{ m.model || '未指定模型' }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ formatNumber(m.requests) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums text-warning">
                      {{ formatNumber(m.rejected ?? 0) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums" :class="m.errors > 0 ? 'text-destructive' : ''">
                      {{ formatPercent(errorRate(m.requests, m.errors)) }}
                    </TableCell>
                    <TableCell class="text-right whitespace-nowrap tabular-nums">
                      {{ formatCompact(m.inputTokens) }} / {{ formatCompact(m.outputTokens) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ money(m.charge) }}
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle class="text-base">
                按渠道
              </CardTitle>
              <CardDescription>请求量前 50 的渠道（已删除渠道显示名称快照）</CardDescription>
            </CardHeader>
            <CardContent class="overflow-x-auto">
              <Skeleton v-if="loading && !data" class="h-32 w-full" />
              <p v-else-if="!data?.byChannel.length" class="text-muted-foreground py-6 text-center text-sm">
                暂无数据
              </p>
              <Table v-else>
                <TableHeader>
                  <TableRow>
                    <TableHead>渠道</TableHead>
                    <TableHead class="text-right">
                      请求
                    </TableHead>
                    <TableHead class="text-right">
                      请求拒绝（4xx）
                    </TableHead>
                    <TableHead class="text-right">
                      失败率（5xx）
                    </TableHead>
                    <TableHead class="text-right">
                      P95 延迟
                    </TableHead>
                    <TableHead class="text-right">
                      TTFT P95
                    </TableHead>
                    <TableHead class="text-right">
                      TPS P95
                    </TableHead>
                    <TableHead v-if="hasChannelCache" class="text-right" title="缓存读取 Token ÷ 输入 Token（含缓存读写）">
                      缓存命中
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="c in data.byChannel" :key="c.channelId ?? 'none'">
                    <TableCell class="max-w-48 truncate">
                      {{ c.channelName ?? (c.channelId ? c.channelId.slice(0, 8) : '（未路由）') }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ formatNumber(c.requests) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums text-warning">
                      {{ formatNumber(c.rejected ?? 0) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums" :class="c.errors > 0 ? 'text-destructive' : ''">
                      {{ formatPercent(errorRate(c.requests, c.errors)) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ formatMs(c.latencyP95Ms) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ formatMs(c.ttftP95Ms) }}
                    </TableCell>
                    <TableCell class="text-right tabular-nums">
                      {{ c.tpsP95?.toFixed(1) ?? '—' }}
                    </TableCell>
                    <TableCell v-if="hasChannelCache" class="text-right tabular-nums" :title="c.cacheReadTokens != null ? `缓存读 ${formatNumber(c.cacheReadTokens)} / 输入 ${formatNumber(c.inputTokens)}` : undefined">
                      {{ cacheHitRate(c) == null ? '—' : formatPercent(cacheHitRate(c)) }}
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </div>

        <Card v-if="byClient" data-testid="stats-clients">
          <CardHeader>
            <CardTitle class="text-base">
              客户端
            </CardTitle>
            <CardDescription>按请求头识别的客户端（按请求量排序）。{{ cacheLegend }}。</CardDescription>
          </CardHeader>
          <CardContent class="overflow-x-auto">
            <Skeleton v-if="loading && !data" class="h-32 w-full" />
            <p v-else-if="!byClient.length" class="text-muted-foreground py-6 text-center text-sm">
              暂无数据
            </p>
            <Table v-else>
              <TableHeader>
                <TableRow>
                  <TableHead>客户端</TableHead>
                  <TableHead class="text-right">
                    请求
                  </TableHead>
                  <TableHead class="text-right">
                    请求拒绝（4xx）
                  </TableHead>
                  <TableHead class="text-right">
                    失败率（5xx）
                  </TableHead>
                  <TableHead class="text-right">
                    输入 / 输出
                  </TableHead>
                  <TableHead class="text-right" title="缓存读取 Token ÷ 输入 Token（含缓存读写）">
                    缓存命中
                  </TableHead>
                  <TableHead class="text-right" title="已绑定的会话中，由绑定渠道处理的请求占比">
                    亲和命中
                  </TableHead>
                  <TableHead class="text-right">
                    收费
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="c in byClient" :key="c.client" :data-client="c.client">
                  <TableCell class="max-w-48">
                    <ClientBadge :client="{ id: c.client, name: c.name, version: null }" />
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ formatNumber(c.requests) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums text-warning">
                    {{ formatNumber(c.rejected ?? 0) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums" :class="c.errors > 0 ? 'text-destructive' : ''">
                    {{ formatPercent(errorRate(c.requests, c.errors)) }}
                  </TableCell>
                  <TableCell class="text-right whitespace-nowrap tabular-nums" :title="`输入 ${formatNumber(c.inputTokens)}（含缓存读 ${formatNumber(c.cacheReadTokens)}、缓存写 ${formatNumber(c.cacheWriteTokens)}）/ 输出 ${formatNumber(c.outputTokens)}`">
                    {{ formatCompact(c.inputTokens) }} / {{ formatCompact(c.outputTokens) }}
                  </TableCell>
                  <TableCell
                    class="text-right tabular-nums"
                    :class="CACHE_TONE_CLASSES[cacheRateTone(c.cacheHitRate, c.inputTokens)]"
                    :title="`缓存读 ${formatNumber(c.cacheReadTokens)} / 输入 ${formatNumber(c.inputTokens)}`"
                    :data-tone="cacheRateTone(c.cacheHitRate, c.inputTokens)"
                  >
                    {{ c.cacheHitRate == null ? '—' : formatPercent(c.cacheHitRate) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums" :title="c.affinityBound ? `命中 ${formatNumber(c.affinityHits)} / 已绑定会话请求 ${formatNumber(c.affinityBound)}` : '没有已绑定会话的请求'">
                    {{ c.affinityHitRate == null ? '—' : formatPercent(c.affinityHitRate) }}
                  </TableCell>
                  <TableCell class="text-right tabular-nums">
                    {{ money(c.charge) }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <Card v-if="data?.byNode?.length">
          <CardHeader>
            <CardTitle>边缘节点表现</CardTitle>
            <CardDescription>按最后一次路由尝试统计，经 Edge 进入并在主站执行的请求单独列出。</CardDescription>
          </CardHeader>
          <CardContent>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>入口节点</TableHead>
                  <TableHead>执行节点</TableHead>
                  <TableHead class="text-right">
                    请求数
                  </TableHead>
                  <TableHead class="text-right">
                    4xx 拒绝
                  </TableHead>
                  <TableHead class="text-right">
                    5xx 失败率
                  </TableHead>
                  <TableHead class="text-right">
                    TTFT P95
                  </TableHead>
                  <TableHead class="text-right">
                    TPS P95
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="n in data.byNode" :key="n.entryNode + '/' + n.executionNode">
                  <TableCell>{{ n.entryNode }}</TableCell>
                  <TableCell>{{ n.executionNode ?? '—' }}</TableCell>
                  <TableCell class="text-right">
                    {{ formatNumber(n.requests) }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ formatNumber(n.rejected) }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ formatPercent(n.errors / n.requests) }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ formatMs(n.ttftP95Ms) }}
                  </TableCell>
                  <TableCell class="text-right">
                    {{ n.tpsP95?.toFixed(1) ?? '—' }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </template>
    </template>
  </div>
</template>

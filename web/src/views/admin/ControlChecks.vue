<script setup lang="ts">
import type { ControlCheck, ProviderResult } from '@/lib/control'
import { computed, onMounted, ref } from 'vue'
import { Play, RefreshCw } from '@lucide/vue'
import EmptyState from '@/components/EmptyState.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { errorMessage } from '@/lib/api'
import { controlApi } from '@/lib/control'
import { formatDateTime } from '@/lib/format'

const props = defineProps<{ ids?: string[] }>()
const items = ref<ControlCheck[]>([])
const busy = ref(false)
const errors = ref<string[]>([])
const latest = computed(() => Math.max(0, ...items.value.map(i => i.version)))
const rows = computed(() => items.value.filter(i => i.version === latest.value))
const paired = computed(() => {
  const stats = { pairs: 0, baseline: 0, incremental: 0, missed: 0, extra: 0, changed: 0, cached: 0, estimated: 0, excluded: 0 }
  for (const row of rows.value) {
    for (const delta of row.results.filter(r => r.shadow && r.incremental)) {
      const base = row.results.find(r => !r.shadow && !r.incremental && !r.fallback && r.pair && r.pair === delta.pair)
      if (row.truncated || !base || base.failure || delta.failure || base.skipped || delta.skipped || (!base.cached && !base.tokens) || !delta.tokens) {
        stats.excluded++
        continue
      }
      stats.pairs++
      stats.baseline += base.tokens ?? 0
      stats.incremental += delta.tokens
      if (base.estimated || delta.estimated) stats.estimated++
      if (delta.fixedCached) stats.cached++
      if (base.hit && !delta.hit) stats.missed++
      if (!base.hit && delta.hit) stats.extra++
      if (base.hit && delta.hit && base.hit !== delta.hit) stats.changed++
    }
  }
  return stats
})
const totals = computed(() => {
  const data = new Map<string, { calls: number, skipped: number, cached: number, failed: number, hits: number, cost: number }>()
  for (const item of rows.value) {
    for (const r of item.results) {
      const key = label(r)
      const n = data.get(key) ?? { calls: 0, skipped: 0, cached: 0, failed: 0, hits: 0, cost: 0 }
      if (r.skipped) n.skipped++
      else if (r.cached) n.cached++
      else n.calls += r.calls ?? 1
      if (r.failure) n.failed++
      if (r.hit) n.hits++
      n.cost += r.cost
      data.set(key, n)
    }
  }
  return Array.from(data.entries())
})
function label(r: ProviderResult) {
  return [r.fallback ? '回退' : r.shadow ? '影子' : '主审', r.kind, r.model, r.incremental && '增量'].filter(Boolean).join(' · ')
}
function compare(row: ControlCheck) {
  if (row.results.some(r => r.failure)) return '调用异常'
  if (row.results.some(r => r.skipped)) return '有预筛跳过'
  if (!row.results.some(r => r.shadow)) return '仅主审'
  const main = row.results.some(r => !r.shadow && r.hit)
  const shadow = row.results.some(r => r.shadow && r.hit)
  if (main === shadow) return main ? '均命中' : '均放行'
  return main ? '仅主审命中' : '仅影子命中'
}
const outcomes = computed(() => {
  const n = new Map<string, number>()
  for (const row of rows.value) n.set(compare(row), (n.get(compare(row)) ?? 0) + 1)
  return [...n]
})
async function load() {
  errors.value = []
  busy.value = true
  items.value = []
  try {
    if (props.ids) {
      const batchId = crypto.randomUUID()
      for (const id of props.ids) {
        try { items.value.push(await controlApi.replay(id, batchId)) }
        catch (e) { errors.value.push(id + ' · ' + errorMessage(e)) }
      }
    }
    else items.value = (await controlApi.checks()).items
  }
  catch (e) { errors.value.push(errorMessage(e)) }
  finally { busy.value = false }
}
onMounted(() => { if (!props.ids) void load() })
</script>

<template>
  <SettingGroup :title="ids ? '模拟审核' : '供应商对比'">
    <template #description>
      {{ ids ? '按时间回放，增量缓存仅在本批内复用。' : '最近 500 条中最新配置版本的数据。' }}仅比较是否命中，分类范围不同会造成差异。费用按配置的千次单价估算，未填单价时不计入。
    </template>
    <template #action>
      <Button variant="outline" size="sm" :disabled="busy" @click="load">
        <Spinner v-if="busy" />
        <Play v-else-if="ids" />
        <RefreshCw v-else />
        {{ busy ? '查询中…' : ids ? '开始回放' : '刷新' }}
      </Button>
    </template>

    <div v-if="errors.length" class="px-6 py-4">
      <Alert variant="destructive">
        <AlertDescription>
          <p v-for="err in errors" :key="err">
            {{ err }}
          </p>
        </AlertDescription>
      </Alert>
    </div>
    <EmptyState v-if="!rows.length && !busy && !errors.length" :title="ids ? '尚未回放' : '还没有对比数据'" :description="ids ? `将对选中的 ${ids.length} 条记录重新审核。` : '有请求经过初筛供应商后，结果会显示在这里。'" />

    <dl v-if="rows.length" class="grid grid-cols-2 gap-px @xl/settings:grid-cols-4">
      <div class="px-6 py-5">
        <dt class="text-muted-foreground text-xs">
          记录
        </dt>
        <dd class="mt-1 text-2xl font-semibold tabular-nums">
          {{ rows.length }}
        </dd>
      </div>
      <div v-for="[name, n] in outcomes" :key="name" class="px-6 py-5">
        <dt class="text-muted-foreground text-xs">
          {{ name }}
        </dt>
        <dd class="mt-1 text-2xl font-semibold tabular-nums">
          {{ n }}
        </dd>
      </div>
    </dl>

    <div v-if="paired.pairs || paired.excluded" class="space-y-2 px-6 py-5 text-sm">
      <p class="font-medium">
        Jev 增量对比 · {{ paired.pairs }} 组 · 排除 {{ paired.excluded }} 组
      </p>
      <p v-if="paired.pairs" class="flex flex-wrap items-center gap-2 text-lg font-semibold tabular-nums">
        {{ paired.baseline.toLocaleString() }} → {{ paired.incremental.toLocaleString() }} 输入 Token
        <Badge v-if="paired.baseline" class="bg-action/10 text-action">
          {{ paired.incremental > paired.baseline ? '增加' : '节省' }} {{ (100 * Math.abs(1 - paired.incremental / paired.baseline)).toFixed(1) }}%
        </Badge>
      </p>
      <p>固定提示命中 {{ paired.cached }} · 仅完整命中 {{ paired.missed }} · 仅增量命中 {{ paired.extra }} · 分类不同 {{ paired.changed }}</p>
      <p class="text-muted-foreground text-xs">
        相同分类、阈值和预筛设置才配对。{{ paired.estimated ? paired.estimated + ' 组含估算值（按请求体字节数折算）。' : '用量以供应商返回值为准。' }}影子测试期间两路均计费，分歧需人工复核。
      </p>
    </div>

    <Table v-if="rows.length">
      <TableHeader>
        <TableRow>
          <TableHead class="pl-6">
            供应商
          </TableHead>
          <TableHead v-for="h in ['调用', '跳过', '缓存', '异常', '命中']" :key="h" class="text-right">
            {{ h }}
          </TableHead>
          <TableHead class="pr-6 text-right">
            估算成本
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        <TableRow v-for="[name, n] in totals" :key="name">
          <TableCell class="pl-6 font-medium">
            {{ name }}
          </TableCell>
          <TableCell v-for="(v, i) in [n.calls, n.skipped, n.cached, n.failed, n.hits]" :key="i" class="text-right tabular-nums">
            {{ v }}
          </TableCell>
          <TableCell class="pr-6 text-right tabular-nums">
            ¥{{ n.cost.toFixed(4) }}
          </TableCell>
        </TableRow>
      </TableBody>
    </Table>

    <Accordion v-if="rows.length" type="multiple">
      <AccordionItem v-for="item in rows" :key="item.requestId" :value="item.requestId" class="px-6">
        <AccordionTrigger class="items-center hover:no-underline">
          <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 font-normal">
            <Badge variant="outline">{{ compare(item) }}</Badge>
            <Badge v-if="item.truncated" variant="secondary">快照已截断</Badge>
            <span class="text-muted-foreground font-mono text-xs break-all">{{ item.requestId }}</span>
            <span class="text-muted-foreground text-xs tabular-nums sm:ml-auto">{{ formatDateTime(item.createdAt) }}</span>
          </span>
        </AccordionTrigger>
        <AccordionContent class="divide-y rounded-lg border p-0">
          <div v-for="(r, i) in item.results" :key="i" class="space-y-1 px-4 py-3">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-medium">{{ label(r) }}</span>
              <Badge :variant="r.failure || r.hit ? 'destructive' : 'secondary'">
                {{ r.skipped ? '预筛跳过' : r.failure || r.hit || '放行' }}
              </Badge>
              <span class="text-muted-foreground ml-auto text-xs tabular-nums">{{ r.cached ? '缓存' : r.millis + ' ms' }}</span>
            </div>
            <p v-if="r.kind === 'jev' && !r.skipped" class="text-muted-foreground text-xs">
              {{ r.calls ?? 0 }} 次调用 · {{ r.estimated ? '约 ' : '' }}{{ r.tokens ?? (r.cached ? 0 : '—') }} Token
              <span v-if="r.incremental"> · 已复用 {{ r.reused ?? 0 }} 条历史 {{ r.fixedCached ? '· 固定提示命中' : '' }}</span>
            </p>
            <p v-if="r.scores?.length" class="text-muted-foreground text-xs">
              {{ r.scores.map(s => s.label + ' ' + (s.probability * 100).toFixed(1) + '%').join(' · ') }}
            </p>
          </div>
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  </SettingGroup>
</template>

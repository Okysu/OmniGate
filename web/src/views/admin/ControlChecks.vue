<script setup lang="ts">
import type { ControlCheck, ProviderResult } from '@/lib/control'
import { computed, onMounted, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { errorMessage } from '@/lib/api'
import { controlApi } from '@/lib/control'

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
  <Card>
    <CardHeader class="flex-row items-center justify-between">
      <CardTitle>{{ ids ? '模拟审核' : '供应商对比' }} · {{ rows.length }} 条</CardTitle>
      <Button variant="outline" :disabled="busy" @click="load">
        {{ busy ? '查询中…' : ids ? '开始回放' : '刷新' }}
      </Button>
    </CardHeader>
    <CardContent class="space-y-4">
      <p class="text-sm text-muted-foreground">
        {{ ids ? '按时间回放，增量缓存仅在本批内复用。' : '最近 500 条中最新配置版本的数据。' }}仅比较是否命中，分类范围不同会造成差异。费用按配置的千次单价估算，未填单价时不计入。
      </p>
      <p v-for="err in errors" :key="err" class="text-sm text-destructive">
        {{ err }}
      </p>
      <div v-if="paired.pairs || paired.excluded" class="space-y-2 rounded-lg border p-4 text-sm">
        <p class="font-medium">
          Jev 增量对比 · {{ paired.pairs }} 组 · 排除 {{ paired.excluded }} 组
        </p>
        <p v-if="paired.pairs" class="text-lg font-semibold tabular-nums">
          {{ paired.baseline.toLocaleString() }} → {{ paired.incremental.toLocaleString() }} 输入 Token
          <span v-if="paired.baseline">（{{ paired.incremental > paired.baseline ? '增加' : '节省' }} {{ (100 * Math.abs(1 - paired.incremental / paired.baseline)).toFixed(1) }}%）</span>
        </p>
        <p>固定提示命中 {{ paired.cached }} · 仅完整命中 {{ paired.missed }} · 仅增量命中 {{ paired.extra }} · 分类不同 {{ paired.changed }}</p>
        <p class="text-xs text-muted-foreground">
          相同分类、阈值和预筛设置才配对。{{ paired.estimated ? paired.estimated + ' 组含估算值（按请求体字节数折算）。' : '用量以供应商返回值为准。' }}影子测试期间两路均计费，分歧需人工复核。
        </p>
      </div>
      <div v-if="rows.length" class="flex flex-wrap gap-3 text-sm">
        <span v-for="key in new Set(rows.map(compare))" :key="key">{{ key }} · {{ rows.filter(r => compare(r) === key).length }}</span>
      </div>
      <Table v-if="rows.length">
        <TableHeader><TableRow><TableHead>供应商</TableHead><TableHead>调用</TableHead><TableHead>跳过</TableHead><TableHead>缓存</TableHead><TableHead>异常</TableHead><TableHead>命中</TableHead><TableHead>估算成本</TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="[name, n] in totals" :key="name">
            <TableCell>{{ name }}</TableCell><TableCell>{{ n.calls }}</TableCell><TableCell>{{ n.skipped }}</TableCell><TableCell>{{ n.cached }}</TableCell><TableCell>{{ n.failed }}</TableCell><TableCell>{{ n.hits }}</TableCell><TableCell>¥{{ n.cost.toFixed(4) }}</TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <details v-for="item in rows" :key="item.requestId" class="border-t pt-2 text-sm">
        <summary class="cursor-pointer break-all">
          {{ item.truncated ? '快照已截断 · ' : '' }}{{ compare(item) }} · {{ new Date(item.createdAt).toLocaleString() }} · {{ item.requestId }}
        </summary>
        <div v-for="(r, i) in item.results" :key="i" class="mt-2 rounded-md bg-muted p-2">
          {{ label(r) }} · {{ r.skipped ? '预筛跳过' : r.failure || r.hit || '放行' }} · {{ r.cached ? '缓存' : r.millis + ' ms' }}
          <p v-if="r.kind === 'jev' && !r.skipped" class="text-xs">
            {{ r.calls ?? 0 }} 次调用 · {{ r.estimated ? '约 ' : '' }}{{ r.tokens ?? (r.cached ? 0 : '—') }} Token
            <span v-if="r.incremental"> · 已复用 {{ r.reused ?? 0 }} 条历史 {{ r.fixedCached ? '· 固定提示命中' : '' }}</span>
          </p>
          <p class="text-xs text-muted-foreground">
            {{ r.scores?.map(s => s.label + ' ' + (s.probability * 100).toFixed(1) + '%').join(' · ') }}
          </p>
        </div>
      </details>
    </CardContent>
  </Card>
</template>

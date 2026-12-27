<script setup lang="ts">
import type { ModelRoute, Sample } from '@/lib/modelRoutes'
import type { Price } from '@/lib/types'
import { ArrowDown, Braces, GitFork, Check, TriangleAlert } from '@lucide/vue'
import { computed, reactive, watch } from 'vue'
import UnitInput from '@/components/UnitInput.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useCurrency } from '@/composables/useCurrency'
import { conditions, modes, simulateRoute } from '@/lib/modelRoutes'

const props = defineProps<{ route: ModelRoute, prices: Map<string, Price> }>()
const { money } = useCurrency()
const sample = reactive<Sample>({ size: 16, high: false, tools: false, prior: 'none' })
const result = computed(() => simulateRoute(props.route, sample))
const choices = computed(() => {
  const r = props.route
  return [{ model: r.primary, title: '首选' }, ...(r.mode !== 'priority' || r.allowAlternate ? [{ model: r.advanced, title: r.mode === 'priority' ? '备用' : '进阶' }] : [])]
})
const priorOptions = [{ id: 'none', label: '新会话' }, { id: 'primary', label: '已用首选' }, { id: 'advanced', label: '已用进阶' }] as const
watch(() => props.route.mode, () => { sample.prior = 'none' })
const cold = computed(() => sample.prior !== 'none' && (sample.prior === 'advanced') !== result.value.advanced)
const quotes = computed(() => choices.value.map(c => ({ ...c, price: props.prices.get(c.model) })))
function setPrior(value: unknown) {
  const choice = priorOptions.find(opt => opt.id === value)
  if (choice) sample.prior = choice.id
}
</script>

<template>
  <Card class="gap-0 py-0">
    <CardHeader class="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3 [.border-b]:pb-3">
      <CardTitle class="text-sm">
        路由试算
      </CardTitle>
      <span class="text-muted-foreground text-xs">仅模拟规则 · 不发送请求</span>
    </CardHeader>
    <div class="route-grid flex flex-col items-center gap-2 px-4 py-5">
      <div class="bg-background inline-flex max-w-full items-center gap-2 rounded-md border px-3 py-1.5 text-sm shadow-xs">
        <Braces class="text-muted-foreground size-4 shrink-0" />
        <code class="truncate">{{ route.alias || 'model' }}</code>
      </div>
      <ArrowDown class="text-muted-foreground size-4" />
      <div class="bg-background flex w-full max-w-sm items-center gap-3 rounded-lg border px-3 py-2.5 shadow-xs">
        <GitFork class="text-muted-foreground size-4 shrink-0" />
        <div>
          <div class="text-sm font-medium">
            {{ modes[route.mode].name }}
          </div>
          <div class="text-muted-foreground mt-0.5 text-xs leading-relaxed">
            {{ conditions(route) }}
          </div>
        </div>
      </div>
      <svg v-if="choices.length === 2" viewBox="0 0 200 22" preserveAspectRatio="none" aria-hidden="true" class="-my-2 h-6 w-full" fill="none" stroke-width="1.5">
        <path d="M100 0 V4 Q100 11 93 11 H57 Q50 11 50 18 V22" vector-effect="non-scaling-stroke" :class="result.advanced ? 'stroke-border' : 'stroke-emerald-600'" />
        <path d="M100 0 V4 Q100 11 107 11 H143 Q150 11 150 18 V22" vector-effect="non-scaling-stroke" :class="result.advanced ? 'stroke-emerald-600' : 'stroke-border'" />
      </svg>
      <ArrowDown v-else class="size-4 text-emerald-600" />
      <div class="grid w-full gap-2" :class="choices.length === 2 ? 'grid-cols-2' : 'grid-cols-1'">
        <div
          v-for="(choice, i) in choices" :key="i" class="bg-background min-w-0 rounded-lg border px-3 py-2.5 shadow-xs"
          :class="Number(result.advanced) === i && 'border-emerald-600/60 ring-1 ring-emerald-600/15'"
        >
          <div class="text-muted-foreground flex items-center justify-between text-xs">
            {{ choice.title }}
            <Check v-if="Number(result.advanced) === i" class="size-3.5 text-emerald-600" />
          </div>
          <div class="mt-1 font-mono text-[13px] font-medium break-all">
            {{ choice.model || '待选择' }}
          </div>
        </div>
      </div>
      <div aria-live="polite" class="mt-1 text-center text-xs font-medium text-emerald-700 dark:text-emerald-400">
        {{ result.reason }} · {{ result.advanced ? '进阶' : '首选' }}模型
      </div>
    </div>
    <div v-if="route.mode !== 'priority'" class="space-y-4 border-t p-4">
      <ToggleGroup v-if="route.mode !== 'dynamic'" :model-value="sample.prior" type="single" variant="outline" size="sm" class="w-full" aria-label="试算会话状态" @update:model-value="setPrior">
        <ToggleGroupItem v-for="opt in priorOptions" :key="opt.id" :value="opt.id" class="data-[state=on]:bg-action/10 data-[state=on]:text-action flex-1 text-xs">
          {{ opt.label }}
        </ToggleGroupItem>
      </ToggleGroup>
      <div class="flex flex-wrap items-center gap-x-5 gap-y-4">
        <Field v-if="route.thresholdKiB" orientation="horizontal" class="w-auto gap-2">
          <FieldLabel for="sample-size" class="text-xs font-normal">
            正文
          </FieldLabel>
          <div class="w-28">
            <UnitInput id="sample-size" type="number" :model-value="sample.size" min="0" max="65536" step="1" suffix="KiB" @update:model-value="sample.size = Number($event)" />
          </div>
        </Field>
        <Field v-if="route.tools" orientation="horizontal" class="w-auto gap-2">
          <Checkbox id="sample-tools" v-model="sample.tools" />
          <FieldLabel for="sample-tools" class="text-xs font-normal">
            声明工具
          </FieldLabel>
        </Field>
        <Field v-if="route.highReasoning" orientation="horizontal" class="w-auto gap-2">
          <Checkbox id="sample-high" v-model="sample.high" />
          <FieldLabel for="sample-high" class="text-xs font-normal">
            高推理
          </FieldLabel>
        </Field>
      </div>
      <Alert v-if="cold" class="border-amber-500/30 bg-amber-500/5 text-amber-700 dark:text-amber-400">
        <TriangleAlert />
        <AlertDescription class="text-xs leading-relaxed text-inherit">
          本轮将切换模型，历史上下文可能按非缓存输入重新计费。
        </AlertDescription>
      </Alert>
    </div>
    <div class="space-y-2 border-t p-4 text-xs leading-relaxed">
      <p class="font-medium">
        基础报价 / 百万 Token
      </p>
      <Table aria-label="基础报价 / 百万 Token" class="text-xs tabular-nums">
        <TableHeader>
          <TableRow class="hover:bg-transparent">
            <TableHead class="h-8 pl-0">
              模型
            </TableHead>
            <TableHead class="h-8 text-right">
              输入
            </TableHead>
            <TableHead class="h-8 text-right">
              缓存读
            </TableHead>
            <TableHead class="h-8 pr-0 text-right">
              输出
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="q in quotes" :key="q.title" class="hover:bg-transparent">
            <TableCell class="pl-0 font-medium">
              {{ q.title }}
            </TableCell>
            <template v-if="q.price">
              <TableCell class="text-right">
                {{ money(q.price.inputPerM) }}
              </TableCell>
              <TableCell class="text-right">
                {{ money(q.price.cacheReadPerM) }}
              </TableCell>
              <TableCell class="pr-0 text-right">
                {{ money(q.price.outputPerM) }}
              </TableCell>
            </template>
            <TableCell v-else colspan="3" class="text-muted-foreground pr-0 text-right">
              {{ q.model ? '暂无公开报价' : '待选择模型' }}
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <p class="text-muted-foreground">
        假设模型均可用。费用还受套餐、阶梯价、时段、缓存命中和实际用量影响。
      </p>
    </div>
  </Card>
</template>

<style scoped>
.route-grid {
  background-color: color-mix(in srgb, var(--muted) 30%, transparent);
  background-image: radial-gradient(color-mix(in srgb, var(--muted-foreground) 19%, transparent) 0.8px, transparent 0.9px);
  background-size: 15px 15px;
}
</style>

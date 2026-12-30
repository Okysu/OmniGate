<script setup lang="ts">
import type { ControlEscalation, ControlEvent, ControlEvidence, ControlSnapshot } from '@/lib/control'
import { computed, onMounted, ref } from 'vue'
import { toast } from 'vue-sonner'
import { ChevronDown, Eye, GitCompareArrows, MoreHorizontal, RefreshCw, ScanSearch, Trash2 } from '@lucide/vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import FilterBar from '@/components/filters/FilterBar.vue'
import FilterText from '@/components/filters/FilterText.vue'
import FilterUser from '@/components/filters/FilterUser.vue'
import SelectionBar from '@/components/SelectionBar.vue'
import DataPagination from '@/components/DataPagination.vue'
import EmptyState from '@/components/EmptyState.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Progress } from '@/components/ui/progress'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { errorMessage } from '@/lib/api'
import { controlActions, controlApi, controlPercent, controlVerdictLabels } from '@/lib/control'
import ControlChecks from './ControlChecks.vue'
import ControlReviewDialog from './ControlReviewDialog.vue'

const props = defineProps<{ canReplay: boolean, /** The tab is on screen: the floating bulk bar belongs to it only. */ active: boolean }>()
const error = ref('')
const events = ref<ControlEvent[]>([])
const total = ref(0)
const page = ref(1)
const loadingEvents = ref(false)
const userId = ref('')
const requestId = ref('')
const selected = ref<ControlEvent | null>(null)
const checked = ref(new Set<string>())
const snapshot = ref<ControlSnapshot | null>(null)
const snapshotLoading = ref(false)
const snapshotError = ref('')
const reviewOpen = ref(false)
const reviewEvents = ref<ControlEvent[]>([])
const replayIds = ref<string[]>([])
const reviewable = computed(() => events.value.filter(event => event.snapshotId))
const checkedEvents = computed(() => reviewable.value.filter(event => checked.value.has(event.id)))
let snapshotVersion = 0
const deleteOpen = ref(false)
const deleteTarget = ref<string | null>(null)
const deleting = ref(false)
const deleteError = ref('')
const detailOpen = computed({ get: () => selected.value !== null, set: (v: boolean) => { if (!v) selected.value = null } })
const escalationStages: Record<ControlEscalation['stage'], string> = { counting: '计数中', reviewed: '已复审', error: '复审失败', skipped: '已跳过' }
function escalationText(e: ControlEscalation) {
  if (e.stage === 'counting') return `新增 ${e.newHits ?? e.hits}/${e.required} 次，未达复审条件`
  if (e.stage === 'reviewed' && e.verdict) {
    const outcome = e.banned ? '确认违规并封禁' : e.verdict.violation ? '违规但置信度不足，未封禁' : e.verdict.insufficientEvidence ? '证据不足，未封禁' : e.verdict.insufficientEvidence === false ? '确认误报，未封禁' : '未确认违规，未封禁'
    return `${outcome} · ${controlVerdictLabels[e.verdict.category]} · 置信度 ${controlPercent(e.verdict.confidence)}`
  }
  return `${escalationStages[e.stage]}${e.error ? `：${e.error}` : ''}`
}
function openDelete(id: string | null) {
  deleteTarget.value = id
  deleteError.value = ''
  deleteOpen.value = true
}
async function deleteRecords() {
  deleting.value = true
  deleteError.value = ''
  try {
    if (deleteTarget.value) await controlApi.remove(deleteTarget.value)
    else await controlApi.clear()
    deleteOpen.value = false
    selected.value = null
    page.value = 1
    await loadEvents()
  }
  catch (e) { deleteError.value = errorMessage(e) }
  finally { deleting.value = false }
}
let eventsVersion = 0
async function loadEvents() {
  const version = ++eventsVersion
  loadingEvents.value = true
  error.value = ''
  try {
    const r = await controlApi.events({ page: page.value, pageSize: 20, userId: userId.value.trim() || undefined, requestId: requestId.value.trim() || undefined })
    // Filters apply at once, so a slow earlier answer must not replace a newer one.
    if (version !== eventsVersion)
      return
    events.value = r.items
    total.value = r.total
    checked.value = new Set()
  }
  catch (e) {
    if (version === eventsVersion) error.value = errorMessage(e)
  }
  finally {
    if (version === eventsVersion) loadingEvents.value = false
  }
}
function search() {
  page.value = 1
  void loadEvents()
}
const evidence = ref<ControlEvidence | null>(null)
const evidenceLoading = ref(false)
const evidenceError = ref('')
async function loadEvidence() {
  if (!selected.value) return
  const version = snapshotVersion
  evidenceLoading.value = true
  evidenceError.value = ''
  try {
    const data = await controlApi.evidence(selected.value.id)
    if (version === snapshotVersion) evidence.value = data
  }
  catch (err) {
    if (version === snapshotVersion) evidenceError.value = errorMessage(err)
  }
  finally {
    if (version === snapshotVersion) evidenceLoading.value = false
  }
}
function showDetail(event: ControlEvent) {
  evidence.value = null
  evidenceError.value = ''
  evidenceLoading.value = false
  snapshotVersion++
  snapshot.value = null
  snapshotLoading.value = false
  snapshotError.value = ''
  selected.value = event
}
async function openEvent(eventId: string) {
  try {
    const { items } = await controlApi.events({ eventId, page: 1, pageSize: 1 })
    if (items[0]) showDetail(items[0])
    else toast.error('原始管控记录已清理')
  }
  catch (err) { toast.error(errorMessage(err)) }
}
defineExpose({ openEvent })
async function loadSnapshot() {
  if (!selected.value?.snapshotId) return
  const version = snapshotVersion
  snapshotLoading.value = true
  snapshotError.value = ''
  try {
    const data = await controlApi.snapshot(selected.value.id)
    if (version === snapshotVersion) snapshot.value = data
  }
  catch (err) {
    if (version === snapshotVersion) snapshotError.value = errorMessage(err)
  }
  finally {
    if (version === snapshotVersion) snapshotLoading.value = false
  }
}
function openReview(items: ControlEvent[]) {
  selected.value = null
  reviewEvents.value = items
  reviewOpen.value = true
}
function applyDecision(id: string, decision: Pick<ControlEvent, 'reviewProbability' | 'reviewThreshold' | 'effectiveHit' | 'reviewedAt'>) {
  const event = events.value.find(item => item.id === id)
  if (event) Object.assign(event, decision)
}
function when(value: string) { return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'short', timeStyle: 'medium', hour12: false }).format(new Date(value)) }

const facts = computed(() => {
  const e = selected.value
  return e
    ? [
        { label: '请求 ID', value: e.requestId, mono: true },
        { label: '用户', value: e.userName, sub: e.userId },
        { label: 'Key', value: e.keyName, sub: e.keyId },
        { label: '渠道', value: e.channelName, sub: e.channelId },
        { label: '协议 / 模型', value: `${e.dialect} · ${e.model}` },
        { label: '处理状态', value: e.actionState === 'pending' ? '等待处理 / 待复核' : e.actionError || '处理完成' },
      ]
    : []
})
onMounted(loadEvents)
</script>

<template>
  <div class="space-y-4">
    <Alert v-if="error" variant="destructive">
      <AlertDescription>{{ error }}</AlertDescription>
    </Alert>
    <div class="flex flex-wrap items-center gap-2">
      <FilterBar class="min-w-0 flex-1" :active="!!(userId || requestId)" @clear="userId = ''; requestId = ''; search()">
        <FilterUser :model-value="userId" :name="events.find(e => e.userId === userId)?.userName" @update:model-value="v => { userId = v; search() }" />
        <FilterText label="请求 ID" :model-value="requestId" @update:model-value="v => { requestId = v; search() }" />
      </FilterBar>
      <Button type="button" variant="ghost" size="icon-sm" aria-label="刷新" :disabled="loadingEvents" @click="search">
        <RefreshCw :class="loadingEvents ? 'animate-spin' : ''" />
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button type="button" variant="ghost" size="icon" aria-label="更多操作">
            <MoreHorizontal />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem variant="destructive" :disabled="!total || loadingEvents" @select="openDelete(null)">
            <Trash2 />
            清空全部记录
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>

    <SelectionBar :count="props.active ? checkedEvents.length : 0" unit="条记录" @clear="checked = new Set()">
      <Button type="button" size="sm" :disabled="loadingEvents" @click="openReview(checkedEvents)">
        <ScanSearch />
        批量复核
      </Button>
      <Button type="button" size="sm" variant="ghost" :title="props.canReplay ? '最多 20 条' : '需先保存审核供应商'" :disabled="checkedEvents.length > 20 || !props.canReplay" @click="replayIds = checkedEvents.slice().reverse().map(e => e.id)">
        <GitCompareArrows />
        回放对比
      </Button>
    </SelectionBar>

    <Card class="gap-0 overflow-hidden py-0">
      <CardContent class="px-0">
        <EmptyState v-if="!events.length" :title="loadingEvents ? '正在读取…' : '暂无记录'" :description="loadingEvents ? undefined : '命中规则或检查异常的请求会出现在这里。'" />
        <Table v-else>
          <TableHeader>
            <TableRow>
              <TableHead class="w-10 pl-4">
                <Checkbox aria-label="选择本页可复核记录" :disabled="!reviewable.length" :model-value="reviewable.length > 0 && checkedEvents.length === reviewable.length ? true : checkedEvents.length ? 'indeterminate' : false" @update:model-value="value => checked = new Set(value === true ? reviewable.map(event => event.id) : [])" />
              </TableHead>
              <TableHead>时间（北京时间）</TableHead><TableHead>用户 / Key</TableHead><TableHead>渠道 / 模型</TableHead><TableHead>分类</TableHead><TableHead>有效判定</TableHead><TableHead>处理</TableHead><TableHead class="w-12" />
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="event in events" :key="event.id" class="cursor-pointer" @click="showDetail(event)">
              <TableCell class="pl-4" @click.stop>
                <Checkbox :aria-label="`选择请求 ${event.requestId}`" :disabled="!event.snapshotId" :model-value="checked.has(event.id)" @update:model-value="value => value === true ? checked.add(event.id) : checked.delete(event.id)" />
              </TableCell>
              <TableCell class="text-muted-foreground tabular-nums">
                {{ when(event.createdAt) }}
              </TableCell>
              <TableCell>
                <p class="font-medium">
                  {{ event.userName }}
                </p>
                <p class="text-muted-foreground text-xs">
                  {{ event.keyName }}
                </p>
              </TableCell>
              <TableCell>
                <p>{{ event.channelName }}</p>
                <p class="text-muted-foreground font-mono text-xs">
                  {{ event.model }}
                </p>
              </TableCell>
              <TableCell class="max-w-56 whitespace-normal">
                <Badge v-if="event.failure" variant="outline" class="mr-1 border-warning/40 text-warning">
                  检查异常
                </Badge>{{ event.reason }}
              </TableCell>
              <TableCell>
                <p class="font-medium tabular-nums">
                  {{ controlPercent(event.reviewProbability ?? event.probability) }}
                </p>
                <p v-if="event.reviewedAt" class="text-muted-foreground text-xs">
                  {{ event.effectiveHit ? '复核命中' : '复核未命中' }}
                </p>
              </TableCell>
              <TableCell>
                <p>{{ controlActions[event.action] }}</p>
                <p v-if="event.escalation" class="text-xs" :class="event.escalation.banned ? 'text-destructive' : 'text-muted-foreground'">
                  {{ escalationStages[event.escalation.stage] }}{{ event.escalation.stage === 'counting' ? ` ${event.escalation.newHits ?? event.escalation.hits}/${event.escalation.required}` : event.escalation.banned && event.actionState === 'completed' ? ' · 已封禁' : '' }}
                </p>
                <p v-if="event.actionState === 'pending'" class="text-muted-foreground text-xs">
                  等待处理 / 待复核
                </p>
                <p v-if="event.actionError" class="text-destructive text-xs">
                  处理未完成
                </p>
              </TableCell>
              <TableCell class="pr-4">
                <Button type="button" size="icon-sm" variant="ghost" :aria-label="`查看请求 ${event.requestId}`" @click.stop="showDetail(event)">
                  <Eye />
                </Button>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
      <CardFooter v-if="total" class="border-t py-3 [.border-t]:pt-3">
        <DataPagination class="w-full" :page="page" :page-size="20" :total="total" :disabled="loadingEvents" @update:page="p => { page = p; loadEvents() }" />
      </CardFooter>
    </Card>

    <Sheet v-model:open="detailOpen">
      <SheetContent v-if="selected" class="w-full gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl">
        <SheetHeader class="border-b">
          <SheetTitle class="flex items-center gap-2">
            {{ selected.reason || '管控记录' }}
            <Badge variant="outline">
              {{ controlActions[selected.action] }}
            </Badge>
          </SheetTitle>
          <SheetDescription>{{ when(selected.createdAt) }} · 分类概率由模型自动判断，仅供人工复核参考。</SheetDescription>
        </SheetHeader>
        <div class="flex-1 space-y-6 overflow-y-auto p-6 text-sm">
          <section class="space-y-3">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <h3 class="font-medium">
                分类概率
              </h3>
              <p class="text-muted-foreground text-xs">
                初筛阈值 {{ controlPercent(selected.threshold) }}
              </p>
            </div>
            <div v-for="score in selected.scores ?? []" :key="score.label" class="space-y-1.5">
              <div class="flex justify-between gap-4 text-[13px]">
                <span>{{ score.label }}</span><span class="font-medium tabular-nums">{{ (score.probability * 100).toFixed(1) }}%</span>
              </div>
              <Progress :model-value="score.probability * 100" :aria-label="score.label" class="h-1.5" :class="score.probability >= selected.threshold ? '*:data-[slot=progress-indicator]:bg-destructive' : '*:data-[slot=progress-indicator]:bg-action'" />
            </div>
            <p v-if="!selected.scores?.length" class="text-muted-foreground text-[13px]">
              没有分类分数
            </p>
            <p v-if="selected.reviewedAt" class="bg-action/10 text-action rounded-lg px-3 py-2 text-[13px]">
              已应用复核 {{ controlPercent(selected.reviewProbability) }} · 复核阈值 {{ controlPercent(selected.reviewThreshold) }} · {{ selected.effectiveHit ? '命中' : '未命中' }}
            </p>
          </section>

          <section class="space-y-2">
            <h3 class="font-medium">
              文本摘要
            </h3>
            <p class="bg-muted max-h-72 overflow-y-auto rounded-lg p-3 text-[13px] leading-relaxed break-words whitespace-pre-wrap">
              {{ selected.excerpt || '未保存文本摘要' }}
            </p>
          </section>

          <section v-if="selected.escalation" class="space-y-2 rounded-xl border p-4">
            <h3 class="font-medium">
              累计复审
            </h3>
            <p>{{ selected.escalation.banned && selected.actionState !== 'completed' ? '确认违规，封禁未确认完成' : escalationText(selected.escalation) }}</p>
            <p class="text-muted-foreground text-[13px]">
              窗口 {{ Math.round(selected.escalation.windowSeconds / 60) }} 分钟 · 累计 {{ selected.escalation.hits }} 条 · 新增 {{ selected.escalation.newHits ?? selected.escalation.hits }}/{{ selected.escalation.required }}{{ selected.escalation.model ? ` · 模型 ${selected.escalation.model}` : '' }}
            </p>
            <p v-if="selected.escalation.verdict?.reason" class="leading-relaxed">
              {{ selected.escalation.verdict.reason }}
            </p>
            <Button v-if="selected.escalation.evidenceCount && !evidence" type="button" variant="outline" size="sm" :disabled="evidenceLoading" @click="loadEvidence">
              查看送审证据（{{ selected.escalation.evidenceCount }} 条，重复 {{ selected.escalation.duplicates ?? 0 }} 条）
            </Button>
            <p v-if="evidenceError" role="alert" class="text-destructive">
              {{ evidenceError }}
            </p>
            <div v-if="evidence" class="max-h-96 space-y-3 overflow-y-auto overscroll-contain py-2 break-all">
              <article v-for="item in evidence.requests" :key="item.eventId" class="space-y-1 border-t pt-2 text-xs">
                <p>{{ when(item.time) }} · {{ item.model }} · {{ item.jevCategory }}</p>
                <p class="text-muted-foreground">
                  {{ item.requestId }}
                </p>
                <p v-if="item.duplicateOf">
                  正文重复 · {{ item.duplicateOf }}
                </p>
                <p v-else-if="item.sameUserTurnAs">
                  用户文本相同 · {{ item.sameUserTurnAs }}
                </p>
                <p>{{ [item.toolContinuation && '可能是工具续跑', item.truncated && '已截取', item.legacyExcerpt && '旧版摘要'].filter(Boolean).join(' · ') }}</p>
                <pre class="whitespace-pre-wrap">{{ item.excerpt }}</pre>
                <p v-if="item.instructionExcerpt" class="whitespace-pre-wrap">
                  控制指令片段（来源未核实） · {{ item.instructionExcerpt }}
                </p>
                <p v-else-if="item.sameInstructionAs">
                  控制指令片段相同 · {{ item.sameInstructionAs }}
                </p>
                <p v-if="item.platformReply" class="whitespace-pre-wrap">
                  平台回复片段 · {{ item.platformReply }}
                </p>
              </article>
              <Collapsible>
                <CollapsibleTrigger as-child>
                  <Button type="button" variant="ghost" size="sm">
                    送审 JSON
                    <ChevronDown />
                  </Button>
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <pre class="bg-muted rounded-lg p-3 text-xs whitespace-pre-wrap">{{ JSON.stringify(evidence, null, 2) }}</pre>
                </CollapsibleContent>
              </Collapsible>
            </div>
          </section>

          <section class="space-y-2">
            <h3 class="font-medium">
              请求信息
            </h3>
            <dl class="divide-y rounded-xl border">
              <div v-for="f in facts" :key="f.label" class="grid gap-1 px-4 py-2.5 sm:grid-cols-[7rem_1fr]">
                <dt class="text-muted-foreground">
                  {{ f.label }}
                </dt>
                <dd class="min-w-0 break-all" :class="f.mono ? 'font-mono text-xs leading-5' : ''">
                  {{ f.value }}
                  <span v-if="f.sub" class="text-muted-foreground block font-mono text-xs">{{ f.sub }}</span>
                </dd>
              </div>
            </dl>
          </section>

          <section v-if="selected.snapshotId" class="space-y-2">
            <h3 class="font-medium">
              请求快照
            </h3>
            <Button v-if="!snapshot" type="button" variant="outline" size="sm" :disabled="snapshotLoading" @click="loadSnapshot">
              {{ snapshotLoading ? '读取中…' : '查看请求快照' }}
            </Button>
            <template v-else>
              <p class="text-muted-foreground text-[13px] break-all">
                快照来源 {{ snapshot.requestId }} · {{ when(snapshot.createdAt) }}{{ snapshot.truncated ? ' · 已截取' : '' }}
              </p>
              <p v-if="snapshot.requestId !== selected.requestId" class="text-muted-foreground text-[13px]">
                {{ snapshot.legacyShared ? '旧版共享快照来自其他请求，无法确认正文一致，已禁用复核。' : '相同正文复用了此前的快照。' }}
              </p>
              <pre class="bg-muted max-h-72 overflow-auto rounded-lg p-3 text-xs break-all whitespace-pre-wrap">{{ JSON.stringify(snapshot.payload, null, 2) }}</pre>
            </template>
            <p v-if="snapshotError" class="text-destructive" role="alert">
              {{ snapshotError }}
            </p>
          </section>
        </div>
        <SheetFooter class="border-t sm:flex-row">
          <Button type="button" variant="ghost" class="text-destructive hover:text-destructive sm:mr-auto" @click="openDelete(selected.id)">
            <Trash2 />
            删除记录
          </Button>
          <Button type="button" :disabled="!selected.snapshotId || snapshot?.legacyShared" @click="openReview([selected])">
            <ScanSearch />
            模型复核
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>

    <Dialog :open="!!replayIds.length" @update:open="v => { if (!v) replayIds = [] }">
      <DialogContent class="max-h-[85dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader><DialogTitle>快照回放</DialogTitle><DialogDescription>使用已保存的供应商重新审核所选快照，可能产生费用。不会执行处置或写入审核记录。</DialogDescription></DialogHeader>
        <ControlChecks :ids="replayIds" />
      </DialogContent>
    </Dialog>
    <ControlReviewDialog v-model:open="reviewOpen" :events="reviewEvents" @applied="applyDecision" />
    <ConfirmDialog v-model:open="deleteOpen" :title="deleteTarget ? '删除这条管控记录？' : '清空全部管控记录？'" description="删除后无法恢复；已执行的账号处理不会撤销，删除操作会写入审计日志。" destructive :loading="deleting" @confirm="deleteRecords">
      <p v-if="deleteError" class="text-destructive" role="alert">
        {{ deleteError }}
      </p>
    </ConfirmDialog>
  </div>
</template>

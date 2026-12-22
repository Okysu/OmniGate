<script setup lang="ts">
import type { ControlEscalation, ControlEvent, ControlEvidence, ControlRule, ControlSettings, ControlSnapshot } from '@/lib/control'
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { toast } from 'vue-sonner'
import PageHeader from '@/components/PageHeader.vue'
import FormField from '@/components/FormField.vue'
import MultiSelect from '@/components/MultiSelect.vue'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { errorMessage } from '@/lib/api'
import { controlApi, controlLines, controlPercent, controlVerdictLabels } from '@/lib/control'
import { channelsApi } from '@/lib/endpoints'
import ControlAppeals from './ControlAppeals.vue'
import ControlEscalationTest from './ControlEscalationTest.vue'
import ControlProviders from './ControlProviders.vue'
import ControlChecks from './ControlChecks.vue'
import ControlReviewDialog from './ControlReviewDialog.vue'

const route = useRoute()
const settings = ref<ControlSettings>({ enabled: false, baseUrl: 'https://api.typesafe.ai/v1', model: 'jev-latest', threshold: 0.7, categories: [], failClosed: false, reviewChars: 24000, storeResponse: false, storeExcerpt: true, excerptChars: 1000, storeSnapshots: true, snapshotWindowSeconds: 300, keep: 1000, minChars: 1, timeoutMs: 10000, rules: [], reviewPrompt: '', version: 0, apiKeySet: false, defaultReviewPrompt: '' })
const reviewModelOptions = ref<{ value: string, label: string }[]>([])
// An empty stored prompt means the built-in default; show it for editing.
const reviewPromptText = computed({
  get: () => settings.value.reviewPrompt || settings.value.defaultReviewPrompt,
  set: (v: string) => { settings.value.reviewPrompt = v.trim() === settings.value.defaultReviewPrompt.trim() ? '' : v },
})
const loaded = ref(false)
const apiKey = ref('')
const openAIKey = ref('')
const clearKey = ref(false)
const replayIds = ref<string[]>([])
const saving = ref(false)
const error = ref('')
const channelOptions = ref<{ value: string, label: string }[]>([])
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
const reviewable = computed(() => events.value.filter(event => event.snapshotId))
const checkedEvents = computed(() => reviewable.value.filter(event => checked.value.has(event.id)))
let snapshotVersion = 0
const deleteOpen = ref(false)
const deleteTarget = ref<string | null>(null)
const deleting = ref(false)
const deleteError = ref('')
const detailOpen = computed({ get: () => selected.value !== null, set: (v: boolean) => { if (!v) selected.value = null } })
const actions: Record<ControlRule['action'], string> = { audit: '仅审计', block: '拦截请求', notify: '通知用户', ban: '自动封禁账号', review_ban: '累计复审封禁' }
const escalationStages: Record<ControlEscalation['stage'], string> = { counting: '计数中', reviewed: '已复审', error: '复审失败', skipped: '已跳过' }
function escalationText(e: ControlEscalation) {
  if (e.stage === 'counting') return `新增 ${e.newHits ?? e.hits}/${e.required} 次，未达复审条件`
  if (e.stage === 'reviewed' && e.verdict) {
    const outcome = e.banned ? '确认违规并封禁' : e.verdict.violation ? '违规但置信度不足，未封禁' : e.verdict.insufficientEvidence ? '证据不足，未封禁' : e.verdict.insufficientEvidence === false ? '确认误报，未封禁' : '未确认违规，未封禁'
    return `${outcome} · ${controlVerdictLabels[e.verdict.category]} · 置信度 ${controlPercent(e.verdict.confidence)}`
  }
  return `${escalationStages[e.stage]}${e.error ? `：${e.error}` : ''}`
}
function onAction(rule: ControlRule, value: unknown) {
  rule.action = value as ControlRule['action']
  if (rule.action === 'review_ban') {
    rule.windowSeconds ||= 3600
    rule.windowHits ||= 3
    rule.reviewThreshold ||= 0.8
    rule.reviewModels ??= []
  }
}
async function load() {
  try {
    const [s, channels, reviewModels] = await Promise.all([controlApi.settings(), channelsApi.list({ page: 1, pageSize: 200 }), controlApi.reviewModels().catch(() => ({ models: [] as string[] }))])
    reviewModelOptions.value = reviewModels.models.map(m => ({ value: m, label: m }))
    settings.value = s
    loaded.value = true
    channelOptions.value = channels.items.map(c => ({ value: c.id, label: c.name }))
  }
  catch (e) { error.value = errorMessage(e) }
}
async function save() {
  if (!loaded.value) return
  saving.value = true
  error.value = ''
  try {
    const { apiKeySet: _apiKeySet, openAIKeySet: _openAIKeySet, defaultReviewPrompt: _defaultReviewPrompt, ...body } = settings.value
    settings.value = await controlApi.save({ ...body, ...(clearKey.value || openAIKey.value.trim() ? { openAIKey: clearKey.value ? '' : openAIKey.value.trim() } : {}), ...(apiKey.value.trim() ? { apiKey: apiKey.value.trim() } : {}) })
    apiKey.value = ''
    openAIKey.value = ''
    clearKey.value = false
    toast.success('管控配置已保存')
  }
  catch (e) { error.value = errorMessage(e) }
  finally { saving.value = false }
}
function addRule() {
  settings.value?.rules.push({ id: crypto.randomUUID(), name: '新规则', enabled: false, channelIds: [], models: [], action: 'audit', notifyAdmins: false, notifyUser: false })
}
function moveRule(index: number, delta: number) {
  const rules = settings.value.rules
  const other = index + delta
  if (other < 0 || other >= rules.length) return
  const rule = rules[index]!
  rules[index] = rules[other]!
  rules[other] = rule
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
async function loadEvents() {
  loadingEvents.value = true
  error.value = ''
  try {
    const r = await controlApi.events({ page: page.value, pageSize: 20, userId: userId.value.trim() || undefined, requestId: requestId.value.trim() || undefined })
    events.value = r.items
    total.value = r.total
    checked.value = new Set()
  }
  catch (e) { error.value = errorMessage(e) }
  finally { loadingEvents.value = false }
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
async function openAppealEvent(eventId: string) {
  try {
    const { items } = await controlApi.events({ eventId, page: 1, pageSize: 1 })
    if (items[0]) showDetail(items[0])
    else toast.error('原始管控记录已清理')
  }
  catch (err) { toast.error(errorMessage(err)) }
}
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
onMounted(() => { void load(); void loadEvents() })
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="管控系统" description="按渠道与模型审查请求，记录准确的用户、Key 和请求 ID，并按规则处理。">
      <template #actions>
        <Button :disabled="saving || !loaded" @click="save">
          {{ saving ? '保存中…' : '保存配置' }}
        </Button>
      </template>
    </PageHeader>
    <Dialog :open="!!replayIds.length" @update:open="v => { if (!v) replayIds = [] }">
      <DialogContent class="max-h-[85dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader><DialogTitle>快照回放</DialogTitle><DialogDescription>使用已保存的供应商重新审核所选快照，可能产生费用。不会执行处置或写入审核记录。</DialogDescription></DialogHeader>
        <ControlChecks :ids="replayIds" />
      </DialogContent>
    </Dialog>
    <p v-if="error" class="text-destructive text-sm" role="alert">
      {{ error }}
    </p>
    <Tabs :default-value="route.query.tab === 'appeals' ? 'appeals' : 'settings'">
      <TabsList>
        <TabsTrigger value="settings">
          管控配置
        </TabsTrigger><TabsTrigger value="events">
          审查记录
        </TabsTrigger>
        <TabsTrigger value="checks">
          影子对比
        </TabsTrigger>
        <TabsTrigger value="appeals">
          封禁申诉
        </TabsTrigger>
      </TabsList>
      <TabsContent value="checks" class="pt-4">
        <ControlChecks />
      </TabsContent>
      <TabsContent value="appeals" class="pt-4">
        <ControlAppeals @evidence="openAppealEvent" />
      </TabsContent>
      <TabsContent v-if="loaded" value="settings" class="space-y-6 pt-4">
        <ControlProviders v-model="settings" v-model:secret="openAIKey" v-model:clear="clearKey" :models="reviewModelOptions" />
        <Card>
          <CardHeader><CardTitle>管控与初筛</CardTitle></CardHeader>
          <CardContent class="grid gap-5 sm:grid-cols-2">
            <FormField label="启用管控" for="control-enabled" hint="默认关闭。保存并启用后，仅检查命中规则的请求。">
              <Switch id="control-enabled" v-model="settings.enabled" />
            </FormField>
            <FormField label="检查失败时拦截" for="control-fail-closed" hint="开启后所有匹配规则同步等待主审，检查异常时返回 403。关闭时异常放行并记录。检查异常不会触发封禁。">
              <Switch id="control-fail-closed" v-model="settings.failClosed" />
            </FormField>
            <FormField label="Jev Base URL" for="control-base" hint="默认为官方 API，亦可填写兼容服务的 API 根地址，例如 https://example.com/v1。">
              <Input id="control-base" v-model="settings.baseUrl" />
            </FormField>
            <FormField label="Jev API Key" for="control-key" :hint="settings.apiKeySet ? '已配置。留空保留原 Key，新 Key 保存后加密存储。' : '使用 Jev 时填写。'">
              <Input id="control-key" v-model="apiKey" type="password" autocomplete="new-password" />
            </FormField>
            <FormField label="Jev 模型" for="control-model">
              <Input id="control-model" v-model="settings.model" />
            </FormField>
            <FormField label="默认 Jev 阈值（含回退）" for="control-threshold">
              <Input id="control-threshold" v-model.number="settings.threshold" type="number" min="0" max="1" step="0.01" />
            </FormField>
            <FormField label="超时（毫秒）" for="control-timeout">
              <Input id="control-timeout" v-model.number="settings.timeoutMs" type="number" min="1000" max="30000" />
            </FormField>
            <FormField label="最短文本（字符）" for="control-min">
              <Input id="control-min" v-model.number="settings.minChars" type="number" min="0" max="500" />
            </FormField>
            <FormField label="保留最新记录条数" for="control-keep">
              <Input id="control-keep" v-model.number="settings.keep" type="number" min="1" max="10000" />
            </FormField>
            <FormField label="保存文本摘要" for="control-excerpt">
              <Switch id="control-excerpt" v-model="settings.storeExcerpt" />
            </FormField>
            <FormField label="摘要长度（字符）" for="control-excerpt-length">
              <Input id="control-excerpt-length" v-model.number="settings.excerptChars" type="number" min="180" max="10000" :disabled="!settings.storeExcerpt" />
            </FormField>
            <FormField label="保存请求快照" for="control-snapshots" hint="仅为命中或检查异常的请求保存过滤后的文本，单份上限 1 MB。">
              <Switch id="control-snapshots" v-model="settings.storeSnapshots" />
            </FormField>
            <FormField label="快照去重窗口（秒）" for="control-snapshot-window" hint="仅复用同一用户、模型、协议且请求正文完全相同的快照。">
              <Input id="control-snapshot-window" v-model.number="settings.snapshotWindowSeconds" type="number" min="60" max="86400" :disabled="!settings.storeSnapshots" />
            </FormField>
            <FormField label="审查分类" for="control-categories" hint="每行一类，最多 32 类。格式：名称 | 判断问题 | 命中条件 | 非命中条件；也可仅填写一句问题。清空后不再审查。" class="sm:col-span-2">
              <Textarea id="control-categories" :model-value="settings.categories.join('\n')" rows="9" @update:model-value="v => { if (settings) settings.categories = controlLines(String(v)) }" />
            </FormField>
          </CardContent>
        </Card>
        <Card>
          <CardHeader class="flex-row items-center justify-between">
            <CardTitle>累计复审提示词</CardTitle>
            <Button variant="ghost" size="sm" :disabled="!settings.reviewPrompt" @click="settings.reviewPrompt = ''">
              恢复默认
            </Button>
          </CardHeader>
          <CardContent class="space-y-2">
            <p class="text-muted-foreground text-sm">
              窗口内达到次数后，模型复审网络攻击、模型蒸馏和越狱风险。默认及自定义提示词都会追加控制指令检查和 JSON 输出要求。明确要求绕过安全规则的指令可独立构成越狱，正常工具权限、引用和分析不计入。
            </p>
            <div class="grid gap-4 sm:grid-cols-2">
              <FormField label="复审文本总上限（字符）" for="control-review-chars" hint="每轮 10000 至 60000 字符，按送审条数分配，优先保留最近的用户要求。">
                <Input id="control-review-chars" v-model.number="settings.reviewChars" type="number" min="10000" max="60000" />
              </FormField>
              <FormField label="保存平台回复片段" for="control-response" hint="默认关闭。开启后，累计复审命中的可见回复最多保留 800 字符，可能含敏感信息。回复尚未完成或 Edge 直连时可能缺失。">
                <Switch id="control-response" v-model="settings.storeResponse" :disabled="!settings.storeExcerpt" />
              </FormField>
            </div>
            <Textarea id="control-review-prompt" v-model="reviewPromptText" rows="12" aria-label="累计复审提示词" />
          </CardContent>
        </Card>
        <ControlEscalationTest :prompt="settings.reviewPrompt" :model-options="reviewModelOptions" />
        <div class="flex items-center justify-between">
          <h2 class="text-lg font-semibold">
            管控规则
          </h2><Button variant="outline" @click="addRule">
            新增规则
          </Button>
        </div>
        <p class="text-muted-foreground text-sm">
          按顺序采用第一条匹配的启用规则；渠道和模型条件需同时满足。同一次请求不会因重试重复处理。默认仅「拦截请求」同步等待主审，其他动作后台执行。仅命中和检查异常落库，正常放行不保存内容。
        </p>
        <Card v-for="(rule, index) in settings.rules" :key="rule.id">
          <CardHeader class="flex-row items-center justify-between">
            <CardTitle>规则 {{ index + 1 }}</CardTitle><div class="flex gap-1">
              <Button variant="ghost" size="sm" :disabled="index === 0" @click="moveRule(index, -1)">
                上移
              </Button><Button variant="ghost" size="sm" :disabled="index === settings.rules.length - 1" @click="moveRule(index, 1)">
                下移
              </Button><Button variant="ghost" size="sm" @click="settings.rules.splice(index, 1)">
                移除规则
              </Button>
            </div>
          </CardHeader>
          <CardContent class="grid gap-5 sm:grid-cols-2">
            <FormField :for="`control-name-${rule.id}`" label="规则名称">
              <Input :id="`control-name-${rule.id}`" v-model="rule.name" />
            </FormField>
            <FormField :for="`control-rule-${rule.id}`" label="启用规则">
              <Switch :id="`control-rule-${rule.id}`" v-model="rule.enabled" />
            </FormField>
            <FormField label="适用渠道" hint="未选择则匹配全部渠道。">
              <MultiSelect v-model="rule.channelIds" :options="channelOptions" empty-label="全部渠道" />
            </FormField>
            <FormField :for="`control-models-${rule.id}`" label="适用模型" hint="每行一个模型 ID 或通配符，如 gpt-*；正则以 re: 开头，如 re:^gpt-6\.[12]-(sol|astra)$。留空匹配全部模型。">
              <Textarea :id="`control-models-${rule.id}`" :model-value="rule.models.join('\n')" rows="3" @update:model-value="v => rule.models = controlLines(String(v))" />
            </FormField>
            <FormField label="命中后的动作">
              <Select :model-value="rule.action" @update:model-value="v => onAction(rule, v)">
                <SelectTrigger class="w-full">
                  <SelectValue />
                </SelectTrigger><SelectContent>
                  <SelectItem v-for="(label, value) in actions" :key="value" :value="value">
                    {{ label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </FormField>
            <FormField :for="`control-admins-${rule.id}`" label="通知管理员" hint="向启用的系统管理员发送站内通知，并在 SMTP 可用时发送邮件。">
              <Switch :id="`control-admins-${rule.id}`" v-model="rule.notifyAdmins" />
            </FormField>
            <FormField :for="`control-user-${rule.id}`" label="通知触发用户" hint="通知用户动作始终发送；其他动作可额外开启。">
              <Switch :id="`control-user-${rule.id}`" v-model="rule.notifyUser" />
            </FormField>
            <p v-if="rule.action === 'ban'" class="text-muted-foreground text-sm">
              当前请求放行，命中后停用账号，使其所有 Key 的后续请求失效；无自动解封期限，可由管理员复核后恢复。系统管理员账号不会被自动停用。
            </p>
            <template v-if="rule.action === 'review_ban'">
              <FormField :for="`control-window-${rule.id}`" label="统计窗口（分钟）" hint="按用户和规则滑动统计。每新增指定次数触发复审，保留窗口内此前的命中。">
                <Input :id="`control-window-${rule.id}`" :model-value="(rule.windowSeconds ?? 0) / 60" type="number" min="1" max="43200" @update:model-value="v => rule.windowSeconds = Math.round(Number(v) * 60)" />
              </FormField>
              <FormField :for="`control-hits-${rule.id}`" label="触发复审的命中次数" hint="1—50。人工复核为未命中的记录不计入。">
                <Input :id="`control-hits-${rule.id}`" v-model.number="rule.windowHits" type="number" min="1" max="50" />
              </FormField>
              <FormField label="复审模型" hint="平台全局渠道中的文本模型，按顺序尝试。">
                <MultiSelect :model-value="rule.reviewModels ?? []" :options="reviewModelOptions" empty-label="选择平台模型" @update:model-value="v => rule.reviewModels = v" />
              </FormField>
              <FormField :for="`control-review-threshold-${rule.id}`" label="封禁置信度（0—1）" hint="模型判定违规且置信度不低于该值才封禁。">
                <Input :id="`control-review-threshold-${rule.id}`" v-model.number="rule.reviewThreshold" type="number" min="0.01" max="1" step="0.05" />
              </FormField>
              <p class="text-muted-foreground text-sm sm:col-span-2">
                主审命中后放行，复审最近最多 50 条命中摘要。仅当复审确认违规且达到置信度阈值时停用账号。证据不足或复审失败均不封禁。需开启「保存文本摘要」。
              </p>
            </template>
          </CardContent>
        </Card>
      </TabsContent>
      <TabsContent value="events" class="space-y-4 pt-4">
        <div class="flex flex-wrap gap-2">
          <Input v-model="userId" placeholder="按用户 UUID 筛选" class="max-w-sm" /><Input v-model="requestId" placeholder="按请求 ID 筛选" class="max-w-sm" /><Button :disabled="loadingEvents" variant="outline" @click="page = 1; loadEvents()">
            查询 / 刷新
          </Button><Button variant="outline" :disabled="!total || loadingEvents" @click="openDelete(null)">
            清空记录
          </Button>
          <Button :disabled="!checkedEvents.length || loadingEvents" @click="openReview(checkedEvents)">
            批量复核（{{ checkedEvents.length }}）
          </Button>
          <Button variant="outline" :disabled="!checkedEvents.length || checkedEvents.length > 20 || !settings.providers?.length" @click="replayIds = checkedEvents.slice().reverse().map(e => e.id)">
            回放对比（最多 20 条）
          </Button>
        </div>
        <Card>
          <CardContent class="overflow-x-auto pt-4">
            <Table>
              <TableHeader><TableRow><TableHead><Checkbox aria-label="选择本页可复核记录" :disabled="!reviewable.length" :model-value="reviewable.length > 0 && checkedEvents.length === reviewable.length ? true : checkedEvents.length ? 'indeterminate' : false" @update:model-value="value => checked = new Set(value === true ? reviewable.map(event => event.id) : [])" /></TableHead><TableHead>时间（北京时间）</TableHead><TableHead>用户 / Key</TableHead><TableHead>渠道 / 模型</TableHead><TableHead>分类</TableHead><TableHead>有效判定</TableHead><TableHead>处理</TableHead><TableHead /></TableRow></TableHeader>
              <TableBody>
                <TableRow v-for="event in events" :key="event.id">
                  <TableCell><Checkbox :aria-label="`选择请求 ${event.requestId}`" :disabled="!event.snapshotId" :model-value="checked.has(event.id)" @update:model-value="value => value === true ? checked.add(event.id) : checked.delete(event.id)" /></TableCell>
                  <TableCell>{{ when(event.createdAt) }}</TableCell><TableCell>
                    {{ event.userName }}<div class="text-muted-foreground text-xs">
                      {{ event.keyName }}
                    </div>
                  </TableCell><TableCell>
                    {{ event.channelName }}<div class="text-muted-foreground text-xs">
                      {{ event.model }}
                    </div>
                  </TableCell><TableCell>{{ event.failure ? '检查异常：' : '' }}{{ event.reason }}</TableCell><TableCell>
                    {{ controlPercent(event.reviewProbability ?? event.probability) }}<div v-if="event.reviewedAt" class="text-muted-foreground text-xs">
                      {{ event.effectiveHit ? '复核命中' : '复核未命中' }}
                    </div>
                  </TableCell><TableCell>
                    {{ actions[event.action] }}<div v-if="event.escalation" class="text-muted-foreground text-xs" :class="event.escalation.banned ? 'text-destructive' : ''">
                      {{ escalationStages[event.escalation.stage] }}{{ event.escalation.stage === 'counting' ? ` ${event.escalation.newHits ?? event.escalation.hits}/${event.escalation.required}` : event.escalation.banned && event.actionState === 'completed' ? ' · 已封禁' : '' }}
                    </div><div v-if="event.actionState === 'pending'" class="text-muted-foreground text-xs">
                      等待处理 / 待复核
                    </div><div v-if="event.actionError" class="text-destructive text-xs">
                      处理未完成
                    </div>
                  </TableCell><TableCell>
                    <Button size="sm" variant="ghost" @click="showDetail(event)">
                      详情
                    </Button>
                  </TableCell>
                </TableRow>
                <TableRow v-if="!events.length">
                  <TableCell :colspan="8" class="text-muted-foreground py-8 text-center">
                    {{ loadingEvents ? '正在读取…' : '暂无记录' }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <div class="flex items-center justify-end gap-3 text-sm">
          <span>共 {{ total }} 条，第 {{ page }} 页</span><Button variant="outline" size="sm" :disabled="page <= 1 || loadingEvents" @click="page--; loadEvents()">
            上一页
          </Button><Button variant="outline" size="sm" :disabled="page * 20 >= total || loadingEvents" @click="page++; loadEvents()">
            下一页
          </Button>
        </div>
      </TabsContent>
    </Tabs>
    <Dialog v-model:open="detailOpen">
      <DialogContent v-if="selected" class="max-h-[85svh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader><DialogTitle>管控记录详情</DialogTitle><DialogDescription>分类概率是自动判断结果，记录可用于人工复核。</DialogDescription></DialogHeader>
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 text-sm">
          <dt>请求 ID</dt><dd class="break-all font-mono">
            {{ selected.requestId }}
          </dd><dt>用户</dt><dd class="break-all">
            {{ selected.userName }} · {{ selected.userId }}
          </dd><dt>Key</dt><dd class="break-all">
            {{ selected.keyName }} · {{ selected.keyId }}
          </dd><dt>渠道</dt><dd class="break-all">
            {{ selected.channelName }} · {{ selected.channelId }}
          </dd><dt>协议 / 模型</dt><dd>{{ selected.dialect }} · {{ selected.model }}</dd><dt>处理错误</dt><dd class="break-all">
            {{ selected.actionState === 'pending' ? '等待处理 / 待复核' : selected.actionError || '处理完成' }}
          </dd>
        </dl>
        <div v-for="score in selected.scores ?? []" :key="score.label" class="flex justify-between gap-4 text-sm">
          <span>{{ score.label }}</span><span>{{ (score.probability * 100).toFixed(1) }}%</span>
        </div>
        <p class="text-sm">
          初筛阈值 {{ controlPercent(selected.threshold) }}<span v-if="selected.reviewedAt"> · 已应用复核 {{ controlPercent(selected.reviewProbability) }} · 复核阈值 {{ controlPercent(selected.reviewThreshold) }} · {{ selected.effectiveHit ? '命中' : '未命中' }}</span>
        </p>
        <div v-if="selected.escalation" class="space-y-1 rounded-md border p-3 text-sm">
          <p class="font-medium">
            累计复审：{{ selected.escalation.banned && selected.actionState !== 'completed' ? '确认违规，封禁未确认完成' : escalationText(selected.escalation) }}
          </p>
          <p class="text-muted-foreground">
            窗口 {{ Math.round(selected.escalation.windowSeconds / 60) }} 分钟 · 累计 {{ selected.escalation.hits }} 条 · 新增 {{ selected.escalation.newHits ?? selected.escalation.hits }}/{{ selected.escalation.required }}{{ selected.escalation.model ? ` · 模型 ${selected.escalation.model}` : '' }}
          </p>
          <p v-if="selected.escalation.verdict?.reason">
            {{ selected.escalation.verdict.reason }}
          </p>
          <Button v-if="selected.escalation.evidenceCount && !evidence" variant="outline" size="sm" :disabled="evidenceLoading" @click="loadEvidence">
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
            <details>
              <summary class="cursor-pointer">
                送审 JSON
              </summary>
              <pre class="text-xs whitespace-pre-wrap">{{ JSON.stringify(evidence, null, 2) }}</pre>
            </details>
          </div>
        </div>
        <p class="bg-muted rounded-md p-3 text-sm whitespace-pre-wrap break-words">
          {{ selected.excerpt || '未保存文本摘要' }}
        </p>
        <div v-if="snapshot" class="space-y-2 text-sm">
          <p class="break-all">
            快照来源 {{ snapshot.requestId }} · {{ when(snapshot.createdAt) }}{{ snapshot.truncated ? ' · 已截取' : '' }}
          </p>
          <p v-if="snapshot.requestId !== selected.requestId" class="text-muted-foreground">
            {{ snapshot.legacyShared ? '旧版共享快照来自其他请求，无法确认正文一致，已禁用复核。' : '相同正文复用了此前的快照。' }}
          </p>
          <pre class="bg-muted max-h-72 overflow-auto rounded-md p-3 text-xs whitespace-pre-wrap break-all">{{ JSON.stringify(snapshot.payload, null, 2) }}</pre>
        </div>
        <p v-if="snapshotError" class="text-destructive text-sm" role="alert">
          {{ snapshotError }}
        </p>
        <div class="flex flex-wrap gap-2">
          <Button v-if="selected.snapshotId && !snapshot" variant="outline" :disabled="snapshotLoading" @click="loadSnapshot">
            {{ snapshotLoading ? '读取中…' : '查看请求快照' }}
          </Button>
          <Button :disabled="!selected.snapshotId || snapshot?.legacyShared" @click="openReview([selected])">
            模型复核
          </Button>
          <Button variant="destructive" @click="openDelete(selected.id)">
            删除这条记录
          </Button>
        </div>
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

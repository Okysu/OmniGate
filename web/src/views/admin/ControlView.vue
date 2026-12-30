<script setup lang="ts">
import type { ControlSettings } from '@/lib/control'
import type { SectionTab } from '@/components/settings/SectionTabs.vue'
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { useRoute } from 'vue-router'
import { toast } from 'vue-sonner'
import { Archive, FlaskConical, ListChecks, RotateCcw, Server, SlidersHorizontal } from '@lucide/vue'
import PageHeader from '@/components/PageHeader.vue'
import UnitInput from '@/components/UnitInput.vue'
import SectionTabs from '@/components/settings/SectionTabs.vue'
import SettingGroup from '@/components/settings/SettingGroup.vue'
import SettingRow from '@/components/settings/SettingRow.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { errorMessage } from '@/lib/api'
import { controlApi } from '@/lib/control'
import { channelsApi } from '@/lib/endpoints'
import ControlAppeals from './ControlAppeals.vue'
import ControlCategories from './ControlCategories.vue'
import ControlChecks from './ControlChecks.vue'
import ControlEscalationTest from './ControlEscalationTest.vue'
import ControlEvents from './ControlEvents.vue'
import ControlProviders from './ControlProviders.vue'
import ControlRules from './ControlRules.vue'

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
const saving = ref(false)
const error = ref('')
const channelOptions = ref<{ value: string, label: string }[]>([])
const events = useTemplateRef('events')
const tab = ref(route.query.tab === 'appeals' ? 'appeals' : 'settings')

type Section = 'overview' | 'providers' | 'rules' | 'review' | 'records'
const section = ref<Section>('overview')
const sections: SectionTab<Section>[] = [
  { value: 'overview', label: '总览与分类', icon: SlidersHorizontal },
  { value: 'providers', label: '初筛供应商', icon: Server },
  { value: 'rules', label: '管控规则', icon: ListChecks },
  { value: 'review', label: '累计复审', icon: FlaskConical },
  { value: 'records', label: '记录与留存', icon: Archive },
]

const saved = ref('')
const savedProviders = ref(0)
const dirty = computed(() => loaded.value && (JSON.stringify(settings.value) !== saved.value || !!apiKey.value.trim() || !!openAIKey.value.trim() || clearKey.value))
function accept(s: ControlSettings) {
  settings.value = s
  saved.value = JSON.stringify(settings.value)
  savedProviders.value = s.providers?.length ?? 0
  apiKey.value = ''
  openAIKey.value = ''
  clearKey.value = false
}
function discard() {
  accept(JSON.parse(saved.value) as ControlSettings)
}
async function load() {
  try {
    const [s, channels, reviewModels] = await Promise.all([controlApi.settings(), channelsApi.list({ page: 1, pageSize: 200 }), controlApi.reviewModels().catch(() => ({ models: [] as string[] }))])
    reviewModelOptions.value = reviewModels.models.map(m => ({ value: m, label: m }))
    channelOptions.value = channels.items.map(c => ({ value: c.id, label: c.name }))
    accept(s)
    loaded.value = true
  }
  catch (e) { error.value = errorMessage(e) }
}
async function save() {
  if (!loaded.value) return
  saving.value = true
  error.value = ''
  try {
    const { apiKeySet: _apiKeySet, openAIKeySet: _openAIKeySet, defaultReviewPrompt: _defaultReviewPrompt, ...body } = settings.value
    accept(await controlApi.save({ ...body, ...(clearKey.value || openAIKey.value.trim() ? { openAIKey: clearKey.value ? '' : openAIKey.value.trim() } : {}), ...(apiKey.value.trim() ? { apiKey: apiKey.value.trim() } : {}) }))
    toast.success('管控配置已保存')
  }
  catch (e) { error.value = errorMessage(e) }
  finally { saving.value = false }
}
onMounted(load)
</script>

<template>
  <div class="space-y-6">
    <PageHeader title="管控系统" description="按渠道与模型审查请求，并按规则处理命中的账号。">
      <template v-if="tab === 'settings'" #actions>
        <Badge v-if="dirty" variant="outline" class="border-warning/40 text-warning">
          未保存
        </Badge>
        <Button v-if="dirty" type="button" variant="ghost" :disabled="saving" @click="discard">
          放弃更改
        </Button>
        <Button type="button" :disabled="saving || !dirty" @click="save">
          {{ saving ? '保存中…' : '保存配置' }}
        </Button>
      </template>
    </PageHeader>
    <Alert v-if="error" variant="destructive">
      <AlertDescription>{{ error }}</AlertDescription>
    </Alert>
    <Tabs v-model="tab" class="gap-6">
      <div class="no-scrollbar max-w-full overflow-x-auto">
        <TabsList>
          <TabsTrigger value="settings">
            管控配置
          </TabsTrigger>
          <TabsTrigger value="events">
            审查记录
          </TabsTrigger>
          <TabsTrigger value="checks">
            影子对比
          </TabsTrigger>
          <TabsTrigger value="appeals">
            封禁申诉
          </TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value="settings" force-mount class="data-[state=inactive]:hidden">
        <div v-if="!loaded && !error" class="space-y-6">
          <Skeleton class="h-48 rounded-xl" />
          <Skeleton class="h-72 rounded-xl" />
        </div>
        <SectionTabs v-else-if="loaded" v-model="section" :sections="sections" label="管控配置分组">
          <template #overview>
            <SettingGroup>
              <SettingRow layout="switch" label="启用管控" for="control-enabled" description="只检查命中规则的请求。">
                <Switch id="control-enabled" v-model="settings.enabled" />
              </SettingRow>
              <SettingRow layout="switch" label="检查失败时拦截" for="control-fail-closed" description="开启后，所有匹配规则都会同步等待主审，检查异常时返回 403。关闭时异常放行并记录。检查异常不会触发封禁。">
                <Switch id="control-fail-closed" v-model="settings.failClosed" />
              </SettingRow>
            </SettingGroup>
            <ControlCategories v-model="settings.categories" />
          </template>

          <template #providers>
            <ControlProviders v-model="settings" v-model:secret="openAIKey" v-model:clear="clearKey" :models="reviewModelOptions" />
            <SettingGroup title="Jev 连接" description="Jev 主审、影子和失败回退共用这组设置。">
              <SettingRow label="Base URL" for="control-base" description="默认是官方 API，也可填兼容服务的 API 根地址。">
                <Input id="control-base" v-model="settings.baseUrl" placeholder="https://example.com/v1" class="font-mono text-xs" />
              </SettingRow>
              <SettingRow label="API Key" for="control-key" :description="settings.apiKeySet ? '已加密保存，留空则保留。' : '使用 Jev 时填写。'">
                <Input id="control-key" v-model="apiKey" type="password" autocomplete="new-password" :placeholder="settings.apiKeySet ? '••••••••' : ''" />
              </SettingRow>
              <SettingRow label="模型" for="control-model">
                <Input id="control-model" v-model="settings.model" class="font-mono text-xs" />
              </SettingRow>
              <SettingRow label="默认阈值" for="control-threshold" description="0—1，失败回退到 Jev 时也用它。">
                <Input id="control-threshold" v-model.number="settings.threshold" type="number" min="0" max="1" step="0.01" class="tabular-nums" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="调用限制">
              <SettingRow label="超时" for="control-timeout">
                <UnitInput id="control-timeout" v-model.number="settings.timeoutMs" type="number" min="1000" max="30000" suffix="毫秒" />
              </SettingRow>
              <SettingRow label="最短文本" for="control-min" description="短于此长度的请求不检查。">
                <UnitInput id="control-min" v-model.number="settings.minChars" type="number" min="0" max="500" suffix="字符" />
              </SettingRow>
            </SettingGroup>
          </template>

          <template #rules>
            <ControlRules v-model="settings.rules" :channels="channelOptions" :models="reviewModelOptions" />
          </template>

          <template #review>
            <SettingGroup title="复审提示词" description="窗口内命中达到次数后，由模型复审网络攻击、模型蒸馏和越狱风险。系统始终追加控制指令检查和 JSON 输出要求。">
              <template #action>
                <Button type="button" variant="ghost" size="sm" :disabled="!settings.reviewPrompt" @click="settings.reviewPrompt = ''">
                  <RotateCcw />
                  恢复默认
                </Button>
              </template>
              <div class="space-y-2 px-6 py-5">
                <Textarea id="control-review-prompt" v-model="reviewPromptText" rows="12" class="max-h-96 leading-relaxed" aria-label="累计复审提示词" />
                <p class="text-muted-foreground text-xs">
                  明确要求绕过安全规则的指令可独立构成越狱。正常工具权限、引用和分析不计入。
                </p>
              </div>
              <SettingRow label="复审文本总上限" for="control-review-chars" description="每轮 10000—60000 字符，按送审条数分配，优先保留最近的用户要求。">
                <UnitInput id="control-review-chars" v-model.number="settings.reviewChars" type="number" min="10000" max="60000" suffix="字符" />
              </SettingRow>
              <SettingRow layout="switch" label="保存平台回复片段" for="control-response" description="为命中请求保留最多 800 字符的可见回复，可能含敏感信息。回复未完成或 Edge 直连时可能缺失。需开启「保存文本摘要」。">
                <Switch id="control-response" v-model="settings.storeResponse" :disabled="!settings.storeExcerpt" />
              </SettingRow>
            </SettingGroup>
            <ControlEscalationTest :prompt="settings.reviewPrompt" :model-options="reviewModelOptions" />
          </template>

          <template #records>
            <SettingGroup title="审查记录">
              <SettingRow label="保留最新记录" for="control-keep">
                <UnitInput id="control-keep" v-model.number="settings.keep" type="number" min="1" max="10000" suffix="条" />
              </SettingRow>
              <SettingRow layout="switch" label="保存文本摘要" for="control-excerpt" description="累计复审依赖摘要。">
                <Switch id="control-excerpt" v-model="settings.storeExcerpt" />
              </SettingRow>
              <SettingRow v-if="settings.storeExcerpt" label="摘要长度" for="control-excerpt-length">
                <UnitInput id="control-excerpt-length" v-model.number="settings.excerptChars" type="number" min="180" max="10000" suffix="字符" />
              </SettingRow>
            </SettingGroup>
            <SettingGroup title="请求快照" description="用于模型复核和回放对比。">
              <SettingRow layout="switch" label="保存请求快照" for="control-snapshots" description="只为命中或检查异常的请求保存过滤后的文本，单份上限 1 MB。">
                <Switch id="control-snapshots" v-model="settings.storeSnapshots" />
              </SettingRow>
              <SettingRow v-if="settings.storeSnapshots" label="去重窗口" for="control-snapshot-window" description="只复用同一用户、模型、协议且正文完全相同的快照。">
                <UnitInput id="control-snapshot-window" v-model.number="settings.snapshotWindowSeconds" type="number" min="60" max="86400" suffix="秒" />
              </SettingRow>
            </SettingGroup>
          </template>
        </SectionTabs>
      </TabsContent>
      <TabsContent value="events" force-mount class="data-[state=inactive]:hidden">
        <ControlEvents ref="events" :active="tab === 'events'" :can-replay="savedProviders > 0" />
      </TabsContent>
      <TabsContent value="checks">
        <ControlChecks />
      </TabsContent>
      <TabsContent value="appeals">
        <ControlAppeals @evidence="id => events?.openEvent(id)" />
      </TabsContent>
    </Tabs>
  </div>
</template>

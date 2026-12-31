<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { toast } from 'vue-sonner'
import {
  ArrowDown,
  ArrowUp,
  Copy,
  GripVertical,
  Monitor,
  Smartphone,
  Trash2,
  Plus,
  ArrowLeft,
  ExternalLink,
  Sparkles,
} from '@lucide/vue'
import Disclosure from '@/components/Disclosure.vue'
import ColorPicker from '@/components/ColorPicker.vue'
import { askConfirm } from '@/composables/useConfirm'
import DateTimePicker from '@/components/DateTimePicker.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import MultiSelect from '@/components/MultiSelect.vue'
import {
  benefitDateISO,
  benefitDateInput,
  formatBenefitDate,
  benefitsApi,
  type Campaign,
} from '@/lib/benefits'
import {
  audiences,
  block,
  kinds,
  pageApi,
  presets,
  scenes,
  targets,
  template,
  variables,
  type Preset,
  type RecordPage,
  type Block,
} from '@/lib/benefitPages'
import { errorMessage } from '@/lib/api'
import { billingApi, fetchAllPlans } from '@/lib/endpoints'
import type { PurchaseOption } from '@/lib/types'
import { sampleReport } from '@/lib/annualReport'
import PageImageDialog from './PageImageDialog.vue'
import ReportStory from './ReportStory.vue'
import TopicArt from './TopicArt.vue'
import TopicCanvas from './TopicCanvas.vue'
import TopicSelect from './TopicSelect.vue'
const records = ref<RecordPage[]>([]),
  history = ref<RecordPage[]>([]),
  campaigns = ref<Campaign[]>([]),
  plans = ref<PurchaseOption[]>([])
const edit = ref<RecordPage>(),
  index = ref(0),
  mobile = ref(false),
  busy = ref(false),
  error = ref(''),
  drag = ref(-1)
const page = computed(() => edit.value?.page ?? template('blank', []).page),
  current = computed(() => page.value?.blocks[index.value])
const kind = ref('text'),
  variable = ref('user.name'),
  role = ref('member')
const hints = {
  text: '支持 ## 小标题、- 列表和 **加粗**',
  stats: '每行一个指标，格式为 标签 | 数值',
  table: '每行一行数据，用 | 分列，首行为表头',
  faq: '每行一条，格式为 问题 | 回答',
  progress: '按逗号分隔各档门槛，例如 30,50,100,200',
}
const fields = computed(() =>
  current.value && Object.hasOwn(hints, current.value.kind)
    ? hints[current.value.kind as keyof typeof hints]
    : '',
)
const choices = computed(() =>
  campaigns.value.map((c) => ({
    value: c.id,
    label: c.title,
    hint: c.status === 'draft' ? '草稿' : c.status === 'active' ? '已发布' : '已下线',
  })),
)
const models = ref<{ text: string[], image: string[] }>({ text: [], image: [] })
onMounted(() => pageApi.models().then((m) => (models.value = m), () => {}))
const drawing = ref(false)
const writers = computed(() => ({
  builtin: '内置文案',
  ...Object.fromEntries([...new Set([...models.value.text, page.value.report?.model ?? ''])].filter(Boolean).map((m) => [m, m])),
}))
const sample = computed(() => sampleReport(page.value.report?.year || new Date().getFullYear()))
const rewardPlans = ref<Awaited<ReturnType<typeof fetchAllPlans>>>([])
const previewCampaigns = computed(() =>
  campaigns.value.map((c) => ({
    ...c,
    rewards:
      c.rewards?.map((r) => ({ ...r, plan: rewardPlans.value.find((p) => p.id === r.planId) ?? r.plan })) ??
      null,
    plan: rewardPlans.value.find((p) => p.id === c.planId),
    requirements: [],
    automatic: c.trigger?.auto,
    includeHistory: c.trigger?.includeHistory,
    minPaidInvitees: c.conditions.minPaidInvitees,
    rechargeThreshold: c.trigger?.kind === 'totalRecharge' ? c.trigger.amount : undefined,
  })),
)
function blockNavigation(e: MouseEvent) {
  if ((e.target as Element)?.closest('a')) {
    e.preventDefault()
    e.stopPropagation()
  }
}
function setDefault(on: boolean) {
  if (!page.value || !current.value) return
  for (const b of page.value.blocks) if (b.kind === 'campaigns') b.defaultTab = on && b === current.value
}
function setScene(id: string) {
  const suggested = Object.values(scenes).some((s) => s.color === page.value.color)
  page.value.banner = id
  // A colour picked by hand stays.
  if (suggested) page.value.color = scenes[id as keyof typeof scenes].color
}
function copy<T>(x: T): T {
  return JSON.parse(JSON.stringify(x))
}
async function load() {
  busy.value = true
  error.value = ''
  try {
    const [r, c, p, rewards] = await Promise.all([
      pageApi.admin(),
      benefitsApi.adminList(),
      billingApi.purchaseOptions(),
      fetchAllPlans().catch(() => []),
    ])
    rewardPlans.value = rewards
    records.value = r.items
    campaigns.value = c.items
    plans.value = p.plans
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
async function open(r: RecordPage, duplicate = false) {
  index.value = 0
  history.value = []
  error.value = ''
  edit.value = copy(r)
  if (duplicate) {
    edit.value.slug = ''
    edit.value.version = 0
    edit.value.live = 0
    edit.value.page.title += ' · 副本'
  } else if (!r.version && records.value.some((v) => v.slug === r.slug)) {
    // The preset's usual address is taken by an earlier page.
    edit.value.slug = ''
  } else if (r.version) {
    try {
      const list = await pageApi.history(r.slug)
      if (edit.value?.slug === r.slug) history.value = list.items
    } catch (e) {
      toast.error(errorMessage(e))
    }
  }
}
async function save(action: 'save' | 'publish' | 'offline') {
  if (!edit.value || busy.value) return
  const r = edit.value
  if (!/^[a-z0-9][a-z0-9-]{0,63}$/.test(r.slug) || !r.page.title.trim() || (!r.page.blocks.length && !r.page.report)) {
    toast.error('请填写标题、有效地址，至少保留一个区块')
    return
  }
  if (
    action === 'publish' &&
    !await askConfirm({ title: '发布当前专题版本？', description: '仅展示已发布的关联活动，不会自动启用草稿或发放奖励。', confirmText: '发布' })
  )
    return
  if (action === 'offline' && !await askConfirm({ title: '下架专题并保存当前草稿？', description: '关联活动需单独管理。', confirmText: '下架' })) return
  // The editor stays usable behind the question: only save what was asked about.
  if (busy.value || edit.value !== r) return
  busy.value = true
  try {
    const saved = await pageApi.save(r, action)
    records.value = [saved, ...records.value.filter((v) => v.slug !== saved.slug)]
    edit.value = saved
    history.value = [copy(saved), ...history.value]
    toast.success(action === 'save' ? '草稿已保存' : action === 'publish' ? '专题已发布' : '专题已下架')
  } catch (e) {
    toast.error(errorMessage(e))
  } finally {
    busy.value = false
  }
}
function move(from: number, to: number) {
  const items = page.value?.blocks
  if (!items || !items[from] || to < 0 || to >= items.length) return
  items.splice(to, 0, ...items.splice(from, 1))
  index.value = to
  drag.value = -1
}
function removeBlock(i: number) {
  page.value.blocks.splice(i, 1)
  index.value = Math.max(0, i - 1)
}
function insert(b: Block) {
  if (!page.value) return
  page.value.blocks.push(copy(b))
  index.value = page.value.blocks.length - 1
}
function restore(r: RecordPage) {
  if (edit.value) {
    edit.value.page = copy(r.page)
    index.value = 0
    toast.success('已载入历史内容，保存后生成新版本')
  }
}
function badge(r: RecordPage) {
  return !r.live
    ? '草稿'
    : r.live !== r.version
      ? '线上 v' + r.live + ' · 有新草稿'
      : r.page.startsAt && Date.parse(r.page.startsAt) > Date.now()
        ? '待展示'
        : r.page.endsAt && Date.parse(r.page.endsAt) <= Date.now()
          ? '已结束'
          : '展示中'
}
</script>
<template>
  <main v-if="!edit || !page" class="space-y-6">
    <Button variant="ghost" as-child>
      <RouterLink to="/console/benefits">
        <ArrowLeft />活动中心
      </RouterLink>
    </Button>
    <h1 class="text-2xl font-semibold">
      专题页面
    </h1>
    <p class="text-muted-foreground text-sm">
      从模板开始，或复制已有专题。页面只负责展示，奖励条件和库存由活动管理。
    </p>
    <p v-if="error" role="alert">
      {{ error }} <Button @click="load">
        重试
      </Button>
    </p>
    <section class="space-y-3">
      <h2 class="text-base font-semibold">
        选一个模板
      </h2>
      <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <button
          v-for="(preset, id) in presets"
          :key="id"
          type="button"
          class="group text-left disabled:opacity-60"
          :disabled="busy"
          @click="open(template(id as Preset, campaigns))"
        >
          <span class="relative block aspect-[16/9] overflow-hidden rounded-xl">
            <TopicArt :banner="preset.scene" :color="scenes[preset.scene].color" />
            <span class="absolute inset-0 bg-gradient-to-t from-black/65 to-transparent to-65% transition-opacity group-hover:opacity-75" />
            <span class="absolute inset-x-4 bottom-3 text-lg font-semibold text-white">{{ preset.name }}</span>
          </span>
          <span class="text-muted-foreground mt-2 block text-sm">{{ preset.hint }}</span>
        </button>
      </div>
    </section>
    <h2 v-if="records.length" class="pt-2 text-base font-semibold">
      已有专题
    </h2>
    <div class="grid gap-4 lg:grid-cols-2">
      <div v-for="r in records" :key="r.slug" class="space-y-4 overflow-hidden rounded-xl border p-5">
        <div class="relative -mx-5 -mt-5 h-28">
          <TopicArt :banner="r.page.banner" :cover="r.page.cover" :color="r.page.color" :focus="r.page.focus" />
        </div>
        <div class="flex items-center justify-between gap-3">
          <b>{{ r.page.title }}</b><span class="text-muted-foreground text-xs">{{ badge(r) }}</span>
        </div>
        <p class="text-muted-foreground text-xs">
          /events/{{ r.slug }} · v{{ r.version }} · {{ formatBenefitDate(r.savedAt) }}
        </p>
        <div class="flex gap-2">
          <Button @click="open(r)">
            编辑
          </Button><Button variant="outline" @click="open(r, true)">
            复制为模板
          </Button><Button v-if="r.live" as-child variant="ghost">
            <RouterLink :to="'/events/' + r.slug">
              <ExternalLink />线上页
            </RouterLink>
          </Button>
        </div>
      </div>
    </div>
  </main>
  <main v-else class="space-y-4">
    <div class="flex flex-wrap items-center gap-2">
      <Button variant="ghost" :disabled="busy" @click="edit = undefined">
        <ArrowLeft />专题列表
      </Button>
      <span class="mr-auto text-sm">版本 {{ edit.version }} · {{ badge(edit) }}</span>
      <Button v-if="edit.live" variant="outline" :disabled="busy" @click="save('offline')">
        下架
      </Button>
      <Button variant="outline" :disabled="busy" @click="save('save')">
        保存草稿
      </Button>
      <Button :disabled="busy" @click="save('publish')">
        发布专题
      </Button>
    </div>
    <div class="grid min-w-0 items-start gap-5 xl:grid-cols-[360px_minmax(0,1fr)]">
      <aside class="min-w-0 space-y-4 text-sm">
        <Disclosure title="页面与主题" default-open class="rounded-xl border p-4">
          <div class="grid gap-3">
            <label>标题<Input v-model="page.title" /></label>
            <label>地址 /events/
              <Input
                v-model="edit.slug"
                placeholder="小写字母、数字和短横线，保存后固定"
                :disabled="!!edit.version"
              /></label>
            <label>简介<Textarea v-model="page.summary" /></label>
            <div role="radiogroup" aria-label="头图画面">
              头图画面
              <div class="mt-1 grid grid-cols-4 gap-2">
                <button
                  v-for="(scene, id) in scenes"
                  :key="id"
                  type="button"
                  role="radio"
                  :aria-checked="(page.banner || 'plain') === id"
                  :aria-label="scene.name"
                  :title="scene.name"
                  class="ring-offset-background relative aspect-[4/3] overflow-hidden rounded-md"
                  :class="(page.banner || 'plain') === id ? 'ring-primary ring-2 ring-offset-2' : ''"
                  @click="setScene(id)"
                >
                  <TopicArt :banner="id" :color="id === 'plain' ? page.color : scene.color" />
                </button>
              </div>
            </div>
            <template v-if="page.report">
              <label>统计年份<Input v-model.number="page.report.year" type="number" min="2020" max="2100" /></label>
              <label>俏皮话<TopicSelect
                :model-value="page.report.model || 'builtin'"
                label="文案来源"
                :options="writers"
                @update:model-value="page.report.model = $event === 'builtin' ? undefined : $event"
              /></label>
              <p class="text-muted-foreground text-xs">
                内置文案按每个人的数据挑选。选择模型后，每人首次打开时由平台渠道撰写一次并保存，只发送年度汇总数字和模型、客户端名称，费用由平台承担。写错数字的句子会换回内置文案。
              </p>
            </template>
            <label v-else>专题布局<TopicSelect
              :model-value="page.layout || 'classic'"
              label="专题布局"
              :options="{ classic: '经典 · 逐块排列', featured: '专题 · 分组标签' }"
              @update:model-value="page.layout = $event"
            /></label>
            <template v-if="page.layout === 'featured'">
              <label>横幅角标<Input v-model="page.badge" maxlength="36" placeholder="活动专题" /></label>
              <label class="flex justify-between">横幅倒计时<Switch v-model="page.countdown" /></label>
              <p class="text-muted-foreground text-xs">
                关联活动按区块顺序合并到第一个可见活动的位置，每组一个标签。启用横幅倒计时后，可移除重复的倒计时区块。
              </p>
            </template>
            <label v-if="page.cover || page.banner === 'winter'">图片对齐<TopicSelect
              :model-value="page.focus || 'center'"
              label="图片对齐"
              :options="{ left: '靠左', center: '居中', right: '靠右' }"
              @update:model-value="page.focus = $event"
            /></label>
            <label>自定义封面地址（填写后替换头图画面）<Input v-model="page.cover" placeholder="https://…" /></label>
            <Button variant="outline" class="w-fit" @click="drawing = true">
              <Sparkles />用生图模型画封面
            </Button>
            <div class="grid grid-cols-3 gap-2">
              <div>主题色<ColorPicker v-model="page.color" label="主题色" /></div><label>圆角<Input v-model.number="page.radius" type="number" min="0" max="48" /></label><label>间距<Input v-model.number="page.gap" type="number" min="0" max="64" /></label>
            </div>
            <div>
              开始展示（北京时间）<DateTimePicker
                aria-label="开始展示"
                time-zone="Asia/Shanghai"
                :model-value="benefitDateInput(page.startsAt)"
                @update:model-value="page.startsAt = benefitDateISO($event)"
              />
            </div>
            <div>
              停止展示（北京时间）<DateTimePicker
                aria-label="停止展示"
                time-zone="Asia/Shanghai"
                :model-value="benefitDateInput(page.endsAt)"
                @update:model-value="page.endsAt = benefitDateISO($event)"
              />
            </div>
            <label class="flex items-center justify-between">在活动中心收起关联活动<Switch v-model="page.hideChildren" /></label>
          </div>
        </Disclosure>
        <div class="space-y-2 rounded-xl border p-4">
          <h2 class="font-semibold">
            {{ page.report ? '报告末尾的礼物 · 可不设置' : '布局 · ' + page.blocks.length + ' 个区块' }}
          </h2>
          <div
            v-for="(b, i) in page.blocks"
            :key="i"
            draggable="true"
            class="flex items-center gap-1 rounded-lg border p-1"
            :class="index === i ? 'bg-muted border-primary' : ''"
            @dragstart="drag = i"
            @dragend="drag = -1"
            @dragover.prevent
            @drop.prevent="move(drag, i)"
          >
            <GripVertical class="size-4 shrink-0 cursor-grab" /><button
              class="flex-1 truncate py-1 text-left"
              @click="index = i"
            >
              {{ b.title || kinds[b.kind] }}
            </button>
            <Button size="icon" variant="ghost" aria-label="上移" :disabled="i === 0" @click="move(i, i - 1)">
              <ArrowUp />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              aria-label="下移"
              :disabled="i === page.blocks.length - 1"
              @click="move(i, i + 1)"
            >
              <ArrowDown />
            </Button>
            <Button size="icon" variant="ghost" aria-label="复制" @click="insert(b)">
              <Copy />
            </Button>
            <Button size="icon" variant="ghost" aria-label="删除" @click="removeBlock(i)">
              <Trash2 />
            </Button>
          </div>
          <div class="flex gap-2">
            <TopicSelect v-if="!page.report" v-model="kind" label="区块类型" :options="kinds" /><Button
              @click="insert(page.report ? { ...block('campaigns', '年度礼物'), icon: 'gift', display: 'choices', show: 'member' } : block(kind as Block['kind']))"
            >
              <Plus />{{ page.report ? '添加礼物活动' : '添加' }}
            </Button>
          </div>
        </div>
        <div v-if="current" class="grid min-w-0 gap-3 rounded-xl border p-4">
          <b>{{ index + 1 }} / {{ kinds[current.kind] }}</b>
          <label>区块标题<Input v-model="current.title" /></label>
          <label>显示条件<TopicSelect v-model="current.show" label="显示条件" :options="audiences" /></label>
          <template v-if="current.kind === 'campaigns' || current.kind === 'plans'">
            <MultiSelect
              v-model="current.ids"
              :options="
                current.kind === 'campaigns'
                  ? choices
                  : plans.map((p) => ({ value: p.plan.id, label: p.plan.name }))
              "
              empty-label="搜索并关联"
            />
            <template v-if="current.kind === 'campaigns' && page.layout === 'featured'">
              <label>标签图标<TopicSelect
                :model-value="current.icon || 'gift'"
                label="标签图标"
                :options="{
                  gift: '礼物',
                  tree: '松树',
                  coins: '金币',
                  flame: '火焰',
                  orbit: '轨道',
                  star: '星星',
                }"
                @update:model-value="current.icon = $event"
              /></label>
              <label>奖励布局<TopicSelect
                :model-value="current.display || 'auto'"
                label="奖励布局"
                :options="{ auto: '自动识别', tiers: '阶梯进度', choices: '奖励卡片' }"
                @update:model-value="current.display = $event"
              /></label>
              <label class="flex justify-between">默认打开<Switch :model-value="!!current.defaultTab" @update:model-value="setDefault" /></label>
              <p class="text-muted-foreground text-xs">
                阶梯需使用不同的有效直邀门槛，或统计周期相同的累计充值门槛。条件不符时展示卡片。
              </p>
            </template>
            <label v-else-if="current.kind === 'campaigns'" class="flex justify-between">以标签页展示<Switch v-model="current.tabs" /></label>
          </template>
          <label
            v-if="
              current.kind === 'plans' ||
                (page.layout !== 'featured' && ['stats', 'campaigns'].includes(current.kind))
            "
          >每行列数<Input v-model.number="current.columns" type="number" min="1" max="3" /></label>
          <TopicSelect
            v-if="current.kind === 'button'"
            v-model="current.target"
            label="目标地址"
            :options="targets"
          />
          <TopicSelect
            v-if="current.kind === 'progress'"
            :model-value="current.target === 'invite' ? 'invite' : 'recharge'"
            label="进度来源"
            :options="{ invite: '有效邀请', recharge: '专题期累计充值' }"
            @update:model-value="current.target = $event"
          />
          <label v-if="fields">{{ fields }}<Textarea v-model="current.text" class="min-h-28" /></label>
          <div class="flex gap-2">
            <TopicSelect v-model="variable" label="变量" :options="variables" /><Button
              variant="outline"
              @click="
                fields && current.kind !== 'progress'
                  ? (current.text += '{{' + variable + '}}')
                  : (current.title += '{{' + variable + '}}')
              "
            >
              插入变量
            </Button>
          </div>
        </div>
        <Disclosure v-if="history.length" title="历史版本 · 载入后可另存或发布" class="rounded-xl border p-4">
          <Button
            v-for="v in history"
            :key="v.version"
            variant="ghost"
            class="w-full justify-start"
            @click="restore(v)"
          >
            v{{ v.version }} {{ formatBenefitDate(v.savedAt) }} 载入
          </Button>
        </Disclosure>
      </aside>
      <div
        class="min-w-0 space-y-4 rounded-xl border p-3 xl:sticky xl:top-3 xl:max-h-[90vh] xl:overflow-auto"
      >
        <div class="flex flex-wrap items-center gap-2">
          <span class="mr-auto text-xs">实时预览 · 示例数据</span>
          <div class="w-32">
            <TopicSelect
              v-model="role"
              label="预览身份"
              :options="{ member: '登录用户', guest: '访客', paid: '付费用户' }"
            />
          </div>
          <Button variant="outline" aria-label="桌面预览" @click="mobile = false">
            <Monitor />
          </Button><Button variant="outline" aria-label="手机预览" @click="mobile = true">
            <Smartphone />
          </Button>
        </div>
        <div class="bg-background mx-auto overflow-hidden rounded-lg border" :class="mobile ? 'max-w-[390px]' : ''" @click.capture="blockNavigation">
          <ReportStory
            v-if="page.report"
            class="!h-[720px]"
            :page="page"
            preview
            :campaigns="previewCampaigns"
            :member="role !== 'guest'"
            :report="sample"
            name="示例用户"
            :counts="{}"
            :progress="{ paid: role === 'paid', recharge: '50', quota: {} }"
          />
          <TopicCanvas
            v-else
            :page="page"
            preview
            :campaigns="previewCampaigns"
            :plans="plans"
            :member="role !== 'guest'"
            :name="role === 'guest' ? undefined : '示例用户'"
            :balance="role === 'guest' ? undefined : '20'"
            :counts="role === 'guest' ? undefined : {}"
            :progress="role === 'guest' ? undefined : { paid: role === 'paid', recharge: '50', quota: {} }"
          />
        </div>
      </div>
    </div>
    <PageImageDialog v-model:open="drawing" :models="models.image" :title="page.title" @pick="page.cover = $event" />
  </main>
</template>

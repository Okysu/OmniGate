<script setup lang="ts">
import type { Component } from 'vue'
import { computed, onBeforeUnmount, onMounted, ref, watchEffect } from 'vue'
import {
  ArrowLeftRight,
  ArrowRight,
  BarChart3,
  BookOpen,
  Boxes,
  CheckCircle2,
  LogIn,
  Pause,
  Play,
  ShieldCheck,
  Terminal,
  Wallet,
  Zap,
} from '@lucide/vue'
import CopyButton from '@/components/CopyButton.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useSite } from '@/composables/useSite'
import { CONSOLE_BASE, loginLocation } from '@/lib/paths'
import { usageSnippets } from '@/lib/snippets'
import { useAuthStore } from '@/stores/auth'
import { useSystemStore } from '@/stores/system'
import LandingFooter from './LandingFooter.vue'
import LandingHeader from './LandingHeader.vue'
import ProtocolDiagram from './ProtocolDiagram.vue'

// Public page: only the session probe (/api/me, done by the router guard; a 401
// just means "logged out") and the public /api/system/info are called here.
const auth = useAuthStore()
const system = useSystemStore()

const { siteName, docsUrl } = useSite()
const user = computed(() => auth.user)
const loginTo = loginLocation(CONSOLE_BASE)

watchEffect(() => {
  document.title = `${siteName.value} · 大模型 API 平台`
})

// ── Hero Interactive Multi-Scenario Gateway Inspector ──────────────────────
interface TraceStep {
  label: string
  value: string
  latency: string
  state: 'ok' | 'warn'
}

interface HeroScenario {
  key: 'failover' | 'translate' | 'byok'
  label: string
  endpoint: string
  meta: string
  statusBadge: string
  overhead: string
  streamLine: string
  steps: TraceStep[]
}

const SCENARIOS: HeroScenario[] = [
  {
    key: 'failover',
    label: '故障切换',
    endpoint: '/v1/messages',
    meta: 'claude-sonnet-4 · stream=true',
    statusBadge: '200 OK · SSE',
    overhead: '7.1ms',
    streamLine: '流式响应已无感切至通道 B 并按 Anthropic 格式实时回传',
    steps: [
      { label: '鉴权', value: 'API Key og-…3f9a · 模型与 IP 校验通过', latency: '1.2ms', state: 'ok' },
      { label: '额度', value: '套餐「Pro」· 5 小时会话已用 37%', latency: '0.8ms', state: 'ok' },
      { label: '通道', value: 'channel-us-01 限流 429 → 自动切至 channel-sg-02', latency: '4.1ms', state: 'warn' },
      { label: '转发', value: '同协议原生直连 · 工具调用与思考链透传', latency: '0.6ms', state: 'ok' },
      { label: '计费', value: '1,284 tokens · 实时写入请求日志与账单', latency: '0.4ms', state: 'ok' },
    ],
  },
  {
    key: 'translate',
    label: '跨协议互转',
    endpoint: '/v1/chat/completions',
    meta: 'claude-sonnet-4 · tools + thinking',
    statusBadge: '200 OK · TRANSLATED',
    overhead: '5.4ms',
    streamLine: 'Anthropic 流式块已无损转为 OpenAI Chat Delta 输出',
    steps: [
      { label: '鉴权', value: 'API Key og-…8c21 · 权限校验通过', latency: '1.1ms', state: 'ok' },
      { label: '额度', value: '余额预留成功 · 实时按量扣费模式', latency: '0.9ms', state: 'ok' },
      { label: '路由', value: '命中权重最高健康上游 · anthropic-direct-01', latency: '1.4ms', state: 'ok' },
      { label: '转换', value: 'OpenAI Chat ⇄ Anthropic Messages 流式双向无损转换', latency: '1.6ms', state: 'ok' },
      { label: '计费', value: '2,106 tokens · 含 reasoning_content 明细', latency: '0.4ms', state: 'ok' },
    ],
  },
  {
    key: 'byok',
    label: '自有密钥直连',
    endpoint: '/v1/responses',
    meta: 'gpt-4.1 · 自有渠道优先',
    statusBadge: '200 OK · $0.00',
    overhead: '1.9ms',
    streamLine: '命中自有上游渠道，平台零抽成不计费直连回传',
    steps: [
      { label: '鉴权', value: 'API Key og-…a4d0 · 绑定自有通道策略', latency: '0.6ms', state: 'ok' },
      { label: '计费', value: '自有上游渠道优先 · 平台计费跳过 ($0.00)', latency: '0.2ms', state: 'ok' },
      { label: '通道', value: 'my-openai-prod · 原生 Responses 协议直连', latency: '0.5ms', state: 'ok' },
      { label: '转发', value: '零协议改写 · 原样透传流式事件帧', latency: '0.3ms', state: 'ok' },
      { label: '观测', value: '耗时与 Token 统计已归档，支持团队审计', latency: '0.3ms', state: 'ok' },
    ],
  },
]

const scenarioKey = ref<HeroScenario['key']>('failover')
const currentScenario = computed(() => SCENARIOS.find(s => s.key === scenarioKey.value) ?? SCENARIOS[0]!)
const activeStep = ref<number>(2)
const tracePaused = ref(false)
let traceTimer: ReturnType<typeof setInterval> | undefined

function selectScenario(key: HeroScenario['key']) {
  scenarioKey.value = key
  activeStep.value = 0
  startTraceLoop()
}

function startTraceLoop() {
  clearInterval(traceTimer)
  if (typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches)
    return
  traceTimer = setInterval(() => {
    if (tracePaused.value)
      return
    activeStep.value = (activeStep.value + 1) % currentScenario.value.steps.length
  }, 3200)
}

onMounted(() => {
  void system.ensureLoaded()
  startTraceLoop()
})

onBeforeUnmount(() => {
  clearInterval(traceTimer)
})

// ── Interactive Protocol Matrix inside Bento Card 2 ────────────────────────
const MATRIX_ITEMS = [
  { key: 'chat', name: 'Chat', path: '/v1/chat/completions', note: '兼容全部 OpenAI SDK、Cherry Studio 与 LangChain' },
  { key: 'messages', name: 'Messages', path: '/v1/messages', note: '原生适配 Claude Code，完整保留思考链与工具调用' },
  { key: 'responses', name: 'Responses', path: '/v1/responses', note: '支持新版 OpenAI Responses 流式事件与多模态输入' },
] as const
const activeMatrix = ref<typeof MATRIX_ITEMS[number]['key']>('messages')
const activeMatrixNote = computed(() => MATRIX_ITEMS.find(m => m.key === activeMatrix.value)?.note ?? '')

// ── Architectural Inverse Band Metrics ─────────────────────────────────────
const BAND_METRICS = [
  { figure: '< 8ms', title: '网关自身处理开销', desc: '流式响应逐字透传，不增加业务感知延迟' },
  { figure: '3 大协议', title: '直连优先与无损互转', desc: 'OpenAI Chat、Responses 与 Anthropic Messages 全兼容' },
  { figure: '100%', title: '逐条请求透明可追溯', desc: '模型、通道、耗时、Token 与费用实时落库' },
  { figure: '$0', title: '自有密钥直连零加价', desc: '支持接入自有上游密钥与团队共享通道，免费使用网关能力' },
]

interface Feature {
  index: string
  icon: Component
  title: string
  description: string
  points: string[]
}

const SECONDARY_FEATURES: Feature[] = [
  {
    index: '01',
    icon: Zap,
    title: '流式低延迟',
    description: '流式响应逐字转发，首字即到；平台自身处理开销为毫秒级，请求优先走无需转换的直连通道。',
    points: ['流式逐字输出', '毫秒级平台开销'],
  },
  {
    index: '02',
    icon: Boxes,
    title: '一个 Key，所有模型',
    description: '平台上的所有模型只需一个 API Key；也支持接入你自己的上游密钥，走自有通道不收费。',
    points: ['模型广场', '自带密钥免费用'],
  },
  {
    index: '03',
    icon: Wallet,
    title: '透明计费与套餐',
    description: '按量计费、价格公开，每次请求均有明细；支持余额购套餐、兑换码与邀请返利，超额策略自主可控。',
    points: ['逐条请求账单', '兑换码与返利'],
  },
  {
    index: '04',
    icon: BarChart3,
    title: '用量一目了然',
    description: '每次请求的模型、耗时、tokens 与费用均可追溯，按天统计花费；余额或额度预警自动推送。',
    points: ['请求明细与统计', '邮件与站内提醒'],
  },
]

// Quick start: samples use this deployment's own origin.
const snippets = usageSnippets(window.location.origin)
const SAMPLE_TABS = [
  { key: 'curl', label: 'curl', code: snippets.curl },
  { key: 'python', label: 'Python', code: snippets.openai },
  { key: 'node', label: 'Node.js', code: snippets.openaiNode },
] as const
type SampleKey = typeof SAMPLE_TABS[number]['key']
const sample = ref<SampleKey>('curl')
const sampleIndex = computed(() => SAMPLE_TABS.findIndex(t => t.key === sample.value))
const sampleCode = computed(() => SAMPLE_TABS.find(t => t.key === sample.value)?.code ?? '')

const STEPS = [
  { title: '登录并充值', description: '登录后在「钱包与订阅」中充值或兑换套餐，也可以先接入自己的上游密钥。' },
  { title: '创建 API Key', description: '可按需限制可用模型和允许访问的 IP，完整密钥仅在创建时显示一次。' },
  { title: '将 SDK 指向平台', description: '把 base_url 改为下方地址，其余业务代码与参数保持不变。' },
]

const HERO_FACTS = [
  { value: '毫秒级', label: '平台转发处理开销' },
  { value: '3 种协议', label: 'OpenAI / Responses / Anthropic' },
  { value: '自动熔断', label: '多上游通道无感故障切换' },
]
</script>

<template>
  <div class="bg-background text-foreground flex min-h-svh flex-col">
    <LandingHeader />

    <main id="top" class="flex-1">
      <!-- ── Section 1: Hero (Architectural 12-col split + Interactive Gateway Inspector) ── -->
      <section class="border-border relative flex min-h-[calc(100svh-72px)] items-center border-b py-12 sm:py-16 lg:py-20" data-enter>
        <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
          <div class="grid items-center gap-10 lg:grid-cols-12 lg:gap-12">
            <!-- Left column: 5 cols -->
            <div class="min-w-0 space-y-6 lg:col-span-5">
              <div class="enter-line inline-flex items-center gap-2.5 text-[13px] font-medium text-muted-foreground" style="--enter-delay: 0ms">
                <span class="relative flex size-2">
                  <span class="m-live-ring bg-action absolute inline-flex h-full w-full rounded-full" />
                  <span class="bg-action relative inline-flex size-2 rounded-full" />
                </span>
                <span>统一大模型 API 网关 · 协议自动转换</span>
              </div>

              <h1 class="enter-line text-4xl leading-[1.06] font-semibold tracking-[-0.035em] text-balance sm:text-5xl lg:text-[56px]" style="--enter-delay: 80ms">
                一个入口，<br>
                接入所有大模型。
              </h1>

              <p class="enter-item text-muted-foreground max-w-[46ch] text-base leading-[1.68] text-pretty sm:text-[17px]" style="--enter-delay: 180ms">
                用一个 API Key 调用平台全部大模型：原生兼容 OpenAI 与 Anthropic 接口，流式低延迟输出，多条上游通道自动切换保障稳定，按量计费、价格透明。
              </p>

              <div class="enter-item flex flex-col gap-3 pt-1 sm:flex-row sm:items-center" style="--enter-delay: 250ms">
                <Button v-if="user" size="lg" class="h-11 px-6 text-[15px]" as-child data-testid="hero-primary">
                  <RouterLink :to="CONSOLE_BASE">
                    进入控制台
                    <ArrowRight class="m-arrow" />
                  </RouterLink>
                </Button>
                <Button v-else size="lg" class="h-11 px-6 text-[15px]" as-child data-testid="hero-primary">
                  <RouterLink :to="loginTo">
                    <LogIn />
                    登录控制台
                  </RouterLink>
                </Button>

                <Button v-if="docsUrl" variant="outline" size="lg" class="h-11 px-5 text-[15px]" as-child>
                  <a :href="docsUrl" target="_blank" rel="noopener noreferrer">
                    <BookOpen />
                    阅读文档
                  </a>
                </Button>
                <Button v-else variant="outline" size="lg" class="h-11 px-5 text-[15px]" as-child>
                  <RouterLink :to="{ hash: '#features' }">
                    查看核心能力
                    <ArrowRight class="m-arrow" />
                  </RouterLink>
                </Button>
              </div>

              <p v-if="user" class="enter-item text-muted-foreground text-sm" style="--enter-delay: 300ms">
                当前已登录为 <span class="text-foreground font-medium">{{ user.displayName }}</span>
              </p>

              <!-- Docked 3-fact strip -->
              <dl class="enter-item border-border grid grid-cols-3 gap-4 border-t pt-6" style="--enter-delay: 340ms">
                <div v-for="fact in HERO_FACTS" :key="fact.label" class="min-w-0">
                  <dt class="text-foreground text-base font-semibold tracking-tight tabular-nums sm:text-lg">
                    {{ fact.value }}
                  </dt>
                  <dd class="text-muted-foreground mt-0.5 text-xs leading-snug">
                    {{ fact.label }}
                  </dd>
                </div>
              </dl>
            </div>

            <!-- Right column: 7 cols — Interactive Multi-Scenario Live Gateway Inspector -->
            <div class="enter-media min-w-0 lg:col-span-7" style="--enter-delay: 130ms" aria-label="交互式请求处理链路示意">
              <div class="lit-panel-sky border-border relative overflow-hidden rounded-2xl border p-4 pb-0 sm:p-6 sm:pb-0">
                <!-- Scenario Switcher Bar on the lit ground -->
                <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
                  <div class="bg-card/90 border-border inline-flex items-center gap-1 rounded-lg border p-1 shadow-xs" role="tablist" aria-label="网关演示场景">
                    <button
                      v-for="sc in SCENARIOS"
                      :key="sc.key"
                      type="button"
                      role="tab"
                      :aria-selected="scenarioKey === sc.key"
                      class="rounded-md px-3 py-1 text-xs font-medium transition-colors duration-150"
                      :class="scenarioKey === sc.key
                        ? 'bg-foreground text-background'
                        : 'text-muted-foreground hover:text-foreground'"
                      @click="selectScenario(sc.key)"
                    >
                      {{ sc.label }}
                    </button>
                  </div>

                  <!-- Pause / Resume 32px disc (motion.md) -->
                  <button
                    type="button"
                    class="bg-card/90 border-border text-foreground hover:bg-card flex size-8 shrink-0 items-center justify-center rounded-full border shadow-xs transition-colors"
                    :aria-label="tracePaused ? '继续链路演示' : '暂停链路演示'"
                    :aria-pressed="tracePaused"
                    @click="tracePaused = !tracePaused"
                  >
                    <Play v-if="tracePaused" class="size-3.5 translate-x-[0.5px]" />
                    <Pause v-else class="size-3.5" />
                  </button>
                </div>

                <!-- Real-size solid App Frame -->
                <div class="surface-card-highlight bg-card text-card-foreground border-border overflow-hidden rounded-t-xl border border-b-0 shadow-[0_24px_56px_-18px_rgba(15,23,42,0.24)]">
                  <!-- Window bar -->
                  <div class="border-border flex items-center gap-2.5 border-b px-4 py-3">
                    <span class="flex gap-1.5" aria-hidden="true">
                      <span class="bg-foreground/15 size-2.5 rounded-full" />
                      <span class="bg-foreground/15 size-2.5 rounded-full" />
                      <span class="bg-foreground/15 size-2.5 rounded-full" />
                    </span>
                    <span class="text-muted-foreground ml-1 truncate font-mono text-xs">
                      omnigate · gateway-inspector
                    </span>
                    <span class="ml-auto inline-flex shrink-0 items-center gap-1.5 rounded bg-emerald-500/12 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
                      {{ currentScenario.statusBadge }}
                    </span>
                  </div>

                  <!-- Request header line -->
                  <div class="border-border/70 bg-muted/40 flex flex-wrap items-center gap-2 border-b px-4 py-2.5 font-mono text-xs sm:px-5">
                    <span class="bg-action text-action-foreground rounded px-1.5 py-0.5 text-[11px] font-semibold">POST</span>
                    <span class="text-foreground font-medium">{{ currentScenario.endpoint }}</span>
                    <span class="text-muted-foreground ml-auto text-[11px]">{{ currentScenario.meta }}</span>
                  </div>

                  <!-- Pipeline steps -->
                  <ol class="divide-border/60 divide-y px-4 py-1.5 sm:px-5">
                    <li
                      v-for="(t, i) in currentScenario.steps"
                      :key="`${currentScenario.key}-${t.label}`"
                      class="flex min-w-0 cursor-pointer items-center gap-3 py-2.5 text-xs transition-colors duration-150 sm:text-[13px]"
                      :class="activeStep === i ? 'text-foreground' : 'text-muted-foreground'"
                      @click="activeStep = i"
                    >
                      <span
                        class="flex size-5 shrink-0 items-center justify-center rounded-full transition-colors"
                        :class="activeStep === i
                          ? (t.state === 'warn' ? 'bg-amber-500/15 text-amber-600 dark:text-amber-400' : 'bg-action/15 text-action')
                          : 'bg-muted text-muted-foreground'"
                      >
                        <CheckCircle2 class="size-3.5" aria-hidden="true" />
                      </span>
                      <span
                        class="w-10 shrink-0 font-medium"
                        :class="activeStep === i ? 'text-foreground' : 'text-muted-foreground'"
                      >
                        {{ t.label }}
                      </span>
                      <span class="min-w-0 flex-1 truncate font-mono text-[12px]">
                        {{ t.value }}
                      </span>
                      <span
                        class="shrink-0 font-mono text-[11px] tabular-nums"
                        :class="activeStep === i ? 'text-action font-medium' : 'text-muted-foreground/75'"
                      >
                        {{ t.latency }}
                      </span>
                    </li>
                  </ol>

                  <!-- Response footer -->
                  <div class="border-border/80 bg-muted/35 flex items-center justify-between gap-2 border-t px-4 py-3 text-xs sm:px-5">
                    <span class="text-muted-foreground flex min-w-0 items-center gap-2 truncate">
                      <Terminal class="text-action size-3.5 shrink-0" aria-hidden="true" />
                      <span class="truncate">{{ currentScenario.streamLine }}</span>
                    </span>
                    <span class="text-foreground shrink-0 font-mono text-[11px] font-semibold tabular-nums">
                      网关开销 {{ currentScenario.overhead }}
                    </span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- ── Section 2: Features (Interactive Two-Level Bento with Lit Panels) ── -->
      <section id="features" class="scroll-mt-20 py-20 sm:py-28" aria-labelledby="features-title">
        <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
          <div class="max-w-3xl space-y-3">
            <p class="text-action text-[13px] font-medium">
              为什么选择 {{ siteName }}
            </p>
            <h2 id="features-title" class="text-3xl leading-[1.14] font-semibold tracking-tight text-balance sm:text-[42px]">
              更快、更稳、更省心。<br class="hidden sm:inline">
              <span class="text-muted-foreground">改一个地址，用上平台全部模型。</span>
            </h2>
          </div>

          <!-- Row 1: Two large 6+6 featured cards with lit panels -->
          <div class="mt-12 grid gap-6 lg:grid-cols-2">
            <!-- Featured Card 1: Failover & Circuit Breaker -->
            <article class="surface-card-highlight bg-card border-border flex flex-col overflow-hidden rounded-2xl border p-6 pb-0 sm:p-8 sm:pb-0">
              <div class="space-y-2 pb-6">
                <div class="flex items-center gap-2 text-sm font-medium">
                  <ShieldCheck class="text-action size-4" aria-hidden="true" />
                  <span>稳定可用</span>
                </div>
                <h3 class="text-xl font-semibold tracking-tight">
                  多上游通道自动切换，异常即熔断
                </h3>
                <p class="text-foreground/80 max-w-[46ch] text-[15px] leading-relaxed">
                  同一模型由多条上游通道提供服务，遇到限流或超时自动切到健康通道，业务请求无感续接。
                </p>
              </div>
              <div class="lit-panel-sand mt-auto overflow-hidden rounded-t-xl px-5 pt-6 pb-0">
                <div class="bg-card text-card-foreground border-border space-y-2.5 rounded-t-xl border border-b-0 p-4 shadow-sm">
                  <div class="flex items-center justify-between text-xs">
                    <span class="font-medium">上游健康度与故障转移</span>
                    <span class="text-muted-foreground font-mono">claude-sonnet-4</span>
                  </div>
                  <div class="border-border/80 flex items-center justify-between rounded-lg border px-3 py-2 text-xs opacity-75">
                    <span class="flex items-center gap-2">
                      <span class="size-2 rounded-full bg-amber-500" />
                      <span class="font-mono line-through">channel-us-01</span>
                    </span>
                    <span class="font-mono text-amber-700 dark:text-amber-400">429 限流 · 自动熔断</span>
                  </div>
                  <div class="border-action/45 bg-action/6 flex items-center justify-between rounded-lg border px-3 py-2.5 text-xs">
                    <span class="flex items-center gap-2">
                      <span class="relative flex size-2">
                        <span class="m-live-ring bg-emerald-500 absolute inline-flex h-full w-full rounded-full" />
                        <span class="bg-emerald-500 relative inline-flex size-2 rounded-full" />
                      </span>
                      <span class="font-mono font-semibold">channel-sg-02</span>
                    </span>
                    <span class="font-mono font-medium text-emerald-700 dark:text-emerald-400">200 OK · 142ms</span>
                  </div>
                </div>
              </div>
            </article>

            <!-- Featured Card 2: Interactive Protocol Compatibility Matrix -->
            <article class="surface-card-highlight bg-card border-border flex flex-col overflow-hidden rounded-2xl border p-6 pb-0 sm:p-8 sm:pb-0">
              <div class="space-y-2 pb-6">
                <div class="flex items-center gap-2 text-sm font-medium">
                  <ArrowLeftRight class="text-action size-4" aria-hidden="true" />
                  <span>兼容现有工具</span>
                </div>
                <h3 class="text-xl font-semibold tracking-tight">
                  兼容 OpenAI、Responses 与 Anthropic 接口
                </h3>
                <p class="text-foreground/80 max-w-[46ch] text-[15px] leading-relaxed">
                  Claude Code、Cherry Studio 与各类官方 SDK 只需替换 Base URL，工具调用与思考链完整保留。
                </p>
              </div>
              <div class="lit-panel-sage mt-auto overflow-hidden rounded-t-xl px-5 pt-6 pb-0">
                <div class="bg-card text-card-foreground border-border space-y-3 rounded-t-xl border border-b-0 p-4 shadow-sm">
                  <div class="flex items-center justify-between text-xs">
                    <span class="font-medium">协议兼容矩阵（点击切换）</span>
                    <span class="text-action font-mono">无损流式互转</span>
                  </div>
                  <div class="grid grid-cols-3 gap-2 font-mono text-[11px]">
                    <button
                      v-for="item in MATRIX_ITEMS"
                      :key="item.key"
                      type="button"
                      class="rounded-lg border p-2.5 text-left transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      :class="activeMatrix === item.key
                        ? 'border-action/60 bg-action/8 text-foreground'
                        : 'border-border/80 bg-muted/40 text-muted-foreground hover:border-foreground/20 hover:text-foreground'"
                      @click="activeMatrix = item.key"
                    >
                      <div class="font-semibold" :class="activeMatrix === item.key ? 'text-action' : 'text-foreground'">
                        {{ item.name }}
                      </div>
                      <div class="mt-0.5 truncate text-[10px]">
                        {{ item.path }}
                      </div>
                    </button>
                  </div>
                  <p class="text-muted-foreground border-border/60 border-t pt-2.5 text-xs">
                    {{ activeMatrixNote }}
                  </p>
                </div>
              </div>
            </article>
          </div>

          <!-- Row 2: Four numbered editorial cards -->
          <ul class="mt-6 grid gap-5 sm:grid-cols-2 lg:grid-cols-4">
            <li
              v-for="f in SECONDARY_FEATURES"
              :key="f.title"
              class="m-card-lift surface-card-highlight bg-card border-border flex min-w-0 flex-col gap-3 rounded-2xl border p-6"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="border-border bg-muted/60 text-foreground flex size-10 items-center justify-center rounded-xl border">
                  <component :is="f.icon" class="size-5" aria-hidden="true" />
                </span>
                <span class="text-muted-foreground/50 font-mono text-xs font-medium">
                  {{ f.index }}
                </span>
              </div>
              <h3 class="text-lg font-semibold tracking-tight">
                {{ f.title }}
              </h3>
              <p class="text-foreground/75 text-[15px] leading-relaxed">
                {{ f.description }}
              </p>
              <ul class="mt-auto flex flex-wrap gap-1.5 pt-2">
                <li v-for="p in f.points" :key="p">
                  <Badge variant="secondary" class="font-normal">
                    {{ p }}
                  </Badge>
                </li>
              </ul>
            </li>
          </ul>
        </div>
      </section>

      <!-- ── Section 2.5: Bold Inverse-Contrast Architectural Telemetry Band ── -->
      <section class="bg-foreground text-background py-16 sm:py-24" aria-label="核心架构指标">
        <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
          <div class="grid gap-8 sm:grid-cols-2 lg:grid-cols-4 lg:gap-0 lg:divide-x lg:divide-background/15">
            <div v-for="(m, idx) in BAND_METRICS" :key="m.title" class="space-y-2.5 lg:px-8" :class="idx === 0 ? 'lg:pl-0' : ''">
              <p class="font-mono text-4xl leading-none font-semibold tracking-tight tabular-nums sm:text-[44px]">
                {{ m.figure }}
              </p>
              <p class="pt-1 text-base font-semibold">
                {{ m.title }}
              </p>
              <p class="text-background/70 text-sm leading-relaxed">
                {{ m.desc }}
              </p>
            </div>
          </div>
        </div>
      </section>

      <!-- ── Section 3: Protocol Conversion Architecture ──────────────────── -->
      <section id="protocols" class="bg-card border-border scroll-mt-20 border-b py-20 sm:py-28" aria-labelledby="protocols-title">
        <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
          <div class="mb-12 max-w-3xl space-y-3">
            <p class="text-action text-[13px] font-medium">
              协议转换架构
            </p>
            <h2 id="protocols-title" class="text-3xl leading-[1.15] font-semibold tracking-tight text-balance sm:text-[42px]">
              客户端说什么协议都行。<br class="hidden sm:inline">
              <span class="text-muted-foreground">直连优先，按需无损转换。</span>
            </h2>
            <p class="text-muted-foreground max-w-[60ch] text-base leading-relaxed text-pretty">
              无论使用 OpenAI 还是 Anthropic SDK，平台优先匹配同协议直连通道；跨协议时自动转换请求与流式响应，工具调用与思考内容完整保留。
            </p>
          </div>
          <ProtocolDiagram />
        </div>
      </section>

      <!-- ── Section 4: Quick Start ───────────────────────────────────────── -->
      <section id="quickstart" class="scroll-mt-20 py-20 sm:py-28" aria-labelledby="quickstart-title">
        <div class="mx-auto w-full max-w-[1280px] px-5 sm:px-10">
          <div class="grid items-start gap-10 lg:grid-cols-12 lg:gap-14">
            <!-- Left: 5 cols -->
            <div class="min-w-0 space-y-8 lg:col-span-5">
              <div class="space-y-3">
                <p class="text-action text-[13px] font-medium">
                  快速开始
                </p>
                <h2 id="quickstart-title" class="text-3xl leading-[1.14] font-semibold tracking-tight text-balance sm:text-[42px]">
                  三步接入，<br>
                  <span class="text-muted-foreground">代码几乎不用改。</span>
                </h2>
              </div>

              <ol class="divide-border/70 divide-y border-y border-border/70">
                <li v-for="(s, i) in STEPS" :key="s.title" class="flex gap-4 py-4">
                  <span class="bg-foreground text-background flex size-7 shrink-0 items-center justify-center rounded-md font-mono text-xs font-semibold">
                    0{{ i + 1 }}
                  </span>
                  <div class="min-w-0 space-y-1">
                    <p class="text-[15px] font-semibold">
                      {{ s.title }}
                    </p>
                    <p class="text-muted-foreground text-sm leading-relaxed">
                      {{ s.description }}
                    </p>
                  </div>
                </li>
              </ol>

              <div class="surface-card-highlight bg-card border-border flex min-w-0 items-center gap-2.5 rounded-xl border p-2.5 pl-4">
                <span class="text-muted-foreground shrink-0 font-mono text-xs">Base URL</span>
                <code class="text-foreground min-w-0 flex-1 truncate font-mono text-sm font-medium" data-testid="landing-base-url">{{ snippets.baseUrl }}</code>
                <CopyButton :value="snippets.baseUrl" label="复制 Base URL" variant="outline" size="icon-sm" />
              </div>
            </div>

            <!-- Right: 7 cols — Dark Terminal Code Block with sliding tab pill & ScrollArea -->
            <div class="min-w-0 lg:col-span-7">
              <div class="lp-terminal overflow-hidden rounded-2xl border">
                <div class="flex items-center gap-2 border-b border-white/10 px-3 py-2.5" role="tablist" aria-label="示例语言">
                  <div class="relative grid grid-cols-3 rounded-lg bg-white/6 p-0.5">
                    <span
                      class="pointer-events-none absolute top-0.5 bottom-0.5 left-0.5 w-[calc((100%-4px)/3)] rounded-md bg-white transition-transform duration-240 ease-[cubic-bezier(0.2,0.8,0.2,1)]"
                      :style="{ transform: `translateX(${sampleIndex * 100}%)` }"
                      aria-hidden="true"
                    />
                    <button
                      v-for="t in SAMPLE_TABS"
                      :key="t.key"
                      type="button"
                      role="tab"
                      :aria-selected="sample === t.key"
                      class="relative z-10 rounded-md px-3.5 py-1.5 font-mono text-xs font-medium transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-white/40 focus-visible:outline-none"
                      :class="sample === t.key ? 'text-zinc-950' : 'text-zinc-400 hover:text-zinc-100'"
                      @click="sample = t.key"
                    >
                      {{ t.label }}
                    </button>
                  </div>
                  <CopyButton :value="sampleCode" label="复制代码" class="ml-auto text-zinc-300 hover:bg-white/10 hover:text-white" />
                </div>
                <ScrollArea orientation="horizontal" class="w-full">
                  <pre class="p-5 font-mono text-xs leading-[1.7] text-zinc-100 sm:p-6 sm:text-[13px]"><code>{{ sampleCode }}</code></pre>
                </ScrollArea>
                <p class="border-t border-white/10 px-5 py-3 text-xs text-zinc-400 sm:px-6">
                  示例中的密钥为占位符，请在控制台「API Keys」中创建并替换；可用模型名见「模型广场」。
                </p>
              </div>
            </div>
          </div>
        </div>
      </section>
    </main>

    <LandingFooter />
  </div>
</template>

<style scoped>
/* Code terminal stays deep obsidian in both themes for clean syntax contrast. */
.lp-terminal {
  background: #111215;
  border-color: rgba(255, 255, 255, 0.1);
}
</style>

<script setup lang="ts">
import type { PlazaCurrency, PlazaModel } from '@/lib/types'
import { computed, onBeforeUnmount, onMounted, ref, watchEffect } from 'vue'
import { ArrowRight, BookOpen, LogIn } from '@lucide/vue'
import CopyButton from '@/components/CopyButton.vue'
import PlazaPrice from '@/components/plaza/PlazaPrice.vue'
import QuotaMeter from '@/components/quota/QuotaMeter.vue'
import { Button } from '@/components/ui/button'
import { useSite } from '@/composables/useSite'
import { clientSetups, setupText } from '@/lib/clientSetup'
import { plazaApi } from '@/lib/endpoints'
import { CONSOLE_BASE, loginLocation } from '@/lib/paths'
import { displayNameOf, formatTokenCount, plazaCurrency } from '@/lib/plaza'
import { publicModelPlazaOf } from '@/lib/site'
import { useAuthStore } from '@/stores/auth'
import { useSystemStore } from '@/stores/system'
import GateScene from './GateScene.vue'
import LandingFooter from './LandingFooter.vue'
import LandingHeader from './LandingHeader.vue'

// Public page. Besides the session probe and /api/system/info it only reads the model
// plaza, and only when that is open to this visitor.
const auth = useAuthStore()
const system = useSystemStore()
const { siteName, docsUrl } = useSite()
const user = computed(() => auth.user)
const loginTo = loginLocation(CONSOLE_BASE)

watchEffect(() => {
  document.title = `${siteName.value} · 大模型 API 平台`
})

// ── Models: the section only exists when there are models to show ──
const MODEL_ROWS = 6
const models = ref<PlazaModel[]>([])
const modelCurrency = ref<PlazaCurrency | null>(null)
const currency = computed(() => plazaCurrency(modelCurrency.value, system.info?.currency ?? null))
const ctrl = new AbortController()

onMounted(async () => {
  try {
    await system.ensureLoaded()
    if (!auth.user && !publicModelPlazaOf(system.info))
      return
    const res = await plazaApi.models({ signal: ctrl.signal, publicPage: true })
    models.value = res.items
    modelCurrency.value = res.currency
  }
  catch {
    // Optional section: the page is complete without it.
  }
})
onBeforeUnmount(() => ctrl.abort())

/** Names on the gate: what can be called here, else the families every install starts with. */
const gateNames = computed(() => models.value.length
  ? models.value.slice(0, 16).map(m => displayNameOf(m))
  : ['GPT', 'Claude', 'DeepSeek'])

// ── Client setup ──
function modelFor(protocol: string, prefix: string, fallback: string) {
  const usable = models.value.filter(m => m.protocols.includes(protocol))
  return (usable.find(m => m.model.startsWith(prefix)) ?? usable[0])?.model ?? fallback
}
const origin = window.location.origin
const setups = computed(() => clientSetups(origin, {
  chat: modelFor('openai.chat', 'gpt', 'gpt-4o-mini'),
  responses: modelFor('openai.responses', 'gpt', 'gpt-5.5'),
}, siteName.value))
const client = ref('claude-code')
const setup = computed(() => setups.value.find(s => s.key === client.value) ?? setups.value[0]!)

function onTabKey(e: KeyboardEvent) {
  const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key]
  if (!step)
    return
  e.preventDefault()
  const list = setups.value
  const next = list[(list.indexOf(setup.value) + step + list.length) % list.length]!
  client.value = next.key
  document.getElementById(`setup-tab-${next.key}`)?.focus()
}

const PROTOCOLS = [
  { path: '/v1/chat/completions', name: 'OpenAI Chat', clients: 'OpenAI SDK、Cherry Studio、LangChain' },
  { path: '/v1/responses', name: 'OpenAI Responses', clients: 'Codex、新版 OpenAI SDK' },
  { path: '/v1/messages', name: 'Anthropic Messages', clients: 'Claude Code、Anthropic SDK' },
]

const SAMPLE_LOG = [
  { model: 'claude-sonnet-5', tokens: '2,709 / 441', time: '1.8 s', cost: '$0.015' },
  { model: 'gpt-5.5', tokens: '1,747 / 1,003', time: '2.4 s', cost: '$0.012' },
  { model: 'deepseek-v4', tokens: '4,637 / 613', time: '1.1 s', cost: '$0.002' },
]
</script>

<template>
  <div class="bg-sidebar text-foreground flex min-h-svh flex-col">
    <LandingHeader over-field />

    <main id="top" class="flex-1">
      <!-- Hero: every model on the gate, one address in the doorway. -->
      <section class="landing-field dark text-foreground relative isolate -mt-16 flex h-[max(100svh,720px)] max-h-[1080px] flex-col overflow-hidden" data-enter>
        <GateScene :names="gateNames" class="absolute inset-0 -z-10 size-full" />
        <div class="mx-auto flex w-full max-w-[1200px] flex-col items-center px-5 pt-28 text-center sm:px-8 sm:pt-[clamp(6.5rem,14svh,9.5rem)]">
          <h1 class="enter-line text-[42px] leading-[1.1] font-semibold text-balance sm:text-6xl lg:text-[80px]" style="--enter-delay: 0ms">
            所有大模型，<br class="sm:hidden">一个入口
          </h1>
          <p class="enter-item mt-5 max-w-[32em] text-base leading-relaxed text-pretty sm:text-xl" style="--enter-delay: 100ms">
            代码和工具都不用动，把地址换成 {{ siteName }}，一个 Key 全部调用。
          </p>
          <div class="enter-item mt-7 flex flex-wrap justify-center gap-2.5" style="--enter-delay: 180ms">
            <Button size="lg" class="h-12 px-6 text-base" as-child data-testid="hero-primary">
              <RouterLink :to="user ? CONSOLE_BASE : loginTo">
                <LogIn v-if="!user" />
                {{ user ? '进入控制台' : '登录并创建 Key' }}
                <ArrowRight v-if="user" class="m-arrow" />
              </RouterLink>
            </Button>
            <Button v-if="docsUrl" variant="ghost" size="lg" class="h-12 px-6 text-base" as-child>
              <a :href="docsUrl" target="_blank" rel="noopener noreferrer">
                <BookOpen />
                阅读文档
              </a>
            </Button>
            <Button v-else variant="ghost" size="lg" class="h-12 px-6 text-base" as-child>
              <RouterLink to="/models">
                查看模型与价格
              </RouterLink>
            </Button>
          </div>
        </div>
        <div class="landing-door absolute bottom-7 left-1/2 flex w-[216px] -translate-x-1/2 flex-col items-center gap-2 text-center">
          <span class="text-sm">接口地址</span>
          <code class="font-mono text-[15px] leading-snug font-semibold break-all">{{ origin }}/v1</code>
          <CopyButton :value="`${origin}/v1`" label="复制地址" show-label size="sm" />
        </div>
      </section>

      <!-- Setup: the lines that make the promise true. -->
      <section id="quickstart" class="bg-background scroll-mt-16" aria-labelledby="quickstart-title">
        <div class="mx-auto w-full max-w-[1200px] px-5 py-20 sm:px-8 sm:py-28">
          <h2 id="quickstart-title" class="landing-title">
            改几行配置，马上能用
          </h2>
          <div class="bg-background mt-10 overflow-hidden rounded-2xl border sm:mt-14 md:grid md:grid-cols-[220px_minmax(0,1fr)]">
            <div class="flex [scrollbar-width:none] gap-1 overflow-x-auto border-b p-2.5 md:flex-col md:border-r md:border-b-0 md:p-3" role="tablist" aria-label="选择你的工具" @keydown="onTabKey">
              <button
                v-for="s in setups" :id="`setup-tab-${s.key}`" :key="s.key" type="button" role="tab"
                :aria-selected="s.key === setup.key" aria-controls="setup-panel" :tabindex="s.key === setup.key ? 0 : -1"
                class="h-10 shrink-0 rounded-lg px-3.5 text-left text-[15px] whitespace-nowrap transition-colors"
                :class="s.key === setup.key ? 'bg-action/10 text-action font-medium' : 'text-muted-foreground hover:bg-muted hover:text-foreground'"
                @click="client = s.key"
              >
                {{ s.label }}
              </button>
            </div>
            <div id="setup-panel" role="tabpanel" :aria-labelledby="`setup-tab-${setup.key}`" class="flex min-w-0 flex-col md:min-h-[352px]">
              <div class="text-muted-foreground flex h-12 items-center justify-between gap-3 border-b pr-3 pl-5 text-sm">
                <span class="truncate">{{ setup.place }}</span>
                <CopyButton :value="setupText(setup)" label="复制" show-label size="sm" />
              </div>
              <div class="flex-1 overflow-x-auto py-4 [scrollbar-width:thin]">
                <pre class="w-max min-w-full font-mono text-[13px] leading-7 sm:text-sm sm:leading-7"><code><span
                  v-for="(l, i) in setup.lines" :key="i" class="block border-l-2 px-5"
                  :class="l.changed ? 'border-action bg-action/7 text-foreground' : 'border-transparent text-muted-foreground'"
                >{{ l.text || ' ' }}</span></code></pre>
              </div>
              <p class="text-muted-foreground flex items-center gap-2 border-t px-5 py-3 text-sm">
                <span class="bg-action h-3.5 w-0.5" aria-hidden="true" />
                只需要改标出的几行
              </p>
            </div>
          </div>
        </div>
      </section>

      <!-- Models -->
      <section v-if="models.length" class="bg-sidebar" aria-labelledby="models-title" data-testid="landing-models">
        <div class="mx-auto w-full max-w-[1200px] px-5 py-20 sm:px-8 sm:py-28">
          <div class="flex flex-col gap-6 sm:flex-row sm:items-end sm:justify-between">
            <h2 id="models-title" class="landing-title">
              {{ models.length }} 个模型，<br>价格都写在明处
            </h2>
            <Button variant="outline" size="lg" class="h-11 self-start px-5 text-[15px] sm:self-auto" as-child>
              <RouterLink to="/models">
                全部模型与价格
                <ArrowRight class="m-arrow" />
              </RouterLink>
            </Button>
          </div>
          <ul class="border-foreground/80 mt-10 divide-y border-t-2 sm:mt-14">
            <li v-for="m in models.slice(0, MODEL_ROWS)" :key="m.model" class="flex items-center justify-between gap-4 py-5 sm:py-6">
              <div class="min-w-0">
                <p class="truncate text-xl font-semibold sm:text-3xl">
                  {{ displayNameOf(m) }}
                </p>
                <p v-if="m.vendor || m.contextWindow" class="text-muted-foreground mt-1 truncate text-sm">
                  {{ [m.vendor, m.contextWindow ? `${formatTokenCount(m.contextWindow)} 上下文` : ''].filter(Boolean).join(' · ') }}
                </p>
              </div>
              <PlazaPrice :price="m.price" :currency="currency" variant="compact" class="shrink-0 sm:text-lg" />
            </li>
          </ul>
          <p class="text-muted-foreground mt-4 text-sm">
            按 token 计费的模型显示每 100 万 tokens 的输入 / 输出价格。
          </p>
        </div>
      </section>

      <!-- What you get, shown with the console's own components. -->
      <section id="features" class="bg-background scroll-mt-16" aria-labelledby="features-title">
        <div class="mx-auto w-full max-w-[1200px] px-5 py-20 sm:px-8 sm:py-28">
          <h2 id="features-title" class="landing-title">
            接上之后，心里有数
          </h2>
          <div class="mt-12 divide-y border-t sm:mt-16">
            <article class="grid items-center gap-8 py-12 sm:py-16 lg:grid-cols-2 lg:gap-20">
              <div class="space-y-4">
                <h3 class="text-2xl leading-tight font-semibold sm:text-4xl">
                  还剩多少，几点重置
                </h3>
                <p class="text-muted-foreground max-w-[30em] text-base leading-relaxed text-pretty sm:text-lg">
                  套餐额度只显示剩余量，重置时间精确到分钟。
                </p>
              </div>
              <div class="bg-sidebar space-y-8 rounded-2xl p-6 sm:p-10" role="group" aria-label="额度示例">
                <QuotaMeter title="5 小时额度" :remaining="0.4" left="$0.80" total="$2.00" :reset="{ text: '今天 18:30 重置', hint: '2 小时后' }" />
                <QuotaMeter title="周额度" :remaining="0.7" left="$2.80" total="$4.00" :reset="{ text: '周一 09:00 重置', hint: '3 天后' }" />
              </div>
            </article>

            <article class="grid items-center gap-8 py-12 sm:py-16 lg:grid-cols-2 lg:gap-20">
              <div class="space-y-4">
                <h3 class="text-2xl leading-tight font-semibold sm:text-4xl">
                  上游出问题，请求照样完成
                </h3>
                <p class="text-muted-foreground max-w-[30em] text-base leading-relaxed text-pretty sm:text-lg">
                  同一个模型可以接多条线路。遇到限流或故障会自动换到下一条，出错的线路恢复后再启用。
                </p>
              </div>
              <ol class="bg-sidebar divide-y overflow-hidden rounded-2xl sm:text-lg" aria-label="线路切换示例">
                <li class="flex items-center justify-between gap-4 px-6 py-5 sm:px-10 sm:py-7">
                  <span class="text-muted-foreground">线路 A</span>
                  <span class="text-warning">429 限流，暂停使用</span>
                </li>
                <li class="bg-action text-action-foreground flex items-center justify-between gap-4 px-6 py-5 sm:px-10 sm:py-7">
                  <span class="font-medium">线路 B</span>
                  <span class="font-medium">接手并返回结果</span>
                </li>
                <li class="flex items-center justify-between gap-4 px-6 py-5 sm:px-10 sm:py-7">
                  <span class="text-muted-foreground">线路 C</span>
                  <span class="text-muted-foreground">待命</span>
                </li>
              </ol>
            </article>

            <article class="grid items-center gap-8 py-12 sm:py-16 lg:grid-cols-2 lg:gap-20">
              <div class="space-y-4">
                <h3 class="text-2xl leading-tight font-semibold sm:text-4xl">
                  每一次调用都有记录
                </h3>
                <p class="text-muted-foreground max-w-[30em] text-base leading-relaxed text-pretty sm:text-lg">
                  模型、用量、耗时和费用逐条可查。接入自己的上游密钥时，走自有线路的请求不收费。
                </p>
              </div>
              <div class="bg-sidebar overflow-x-auto rounded-2xl px-6 py-4 sm:px-10 sm:py-6">
                <table class="w-full text-sm whitespace-nowrap tabular-nums" aria-label="请求日志示例">
                  <thead class="text-muted-foreground border-b text-left">
                    <tr>
                      <th class="py-2.5 pr-4 font-normal">
                        模型
                      </th>
                      <th class="hidden px-4 py-2.5 text-right font-normal sm:table-cell">
                        Tokens 入 / 出
                      </th>
                      <th class="px-4 py-2.5 text-right font-normal">
                        耗时
                      </th>
                      <th class="py-2.5 pl-4 text-right font-normal">
                        费用
                      </th>
                    </tr>
                  </thead>
                  <tbody class="divide-y">
                    <tr v-for="r in SAMPLE_LOG" :key="r.model">
                      <td class="py-3 pr-4 font-mono text-[13px]">
                        {{ r.model }}
                      </td>
                      <td class="hidden px-4 py-3 text-right sm:table-cell">
                        {{ r.tokens }}
                      </td>
                      <td class="px-4 py-3 text-right">
                        {{ r.time }}
                      </td>
                      <td class="py-3 pl-4 text-right">
                        {{ r.cost }}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </article>
          </div>
        </div>
      </section>

      <!-- Protocols -->
      <section id="protocols" class="bg-sidebar scroll-mt-16" aria-labelledby="protocols-title">
        <div class="mx-auto w-full max-w-[1200px] px-5 py-20 sm:px-8 sm:py-28">
          <h2 id="protocols-title" class="landing-title">
            三种接口，任选一种
          </h2>
          <p class="text-muted-foreground mt-5 max-w-[38em] text-base leading-relaxed text-pretty sm:text-lg">
            工具说哪种协议都行。模型的上游用的是另一种协议时，{{ siteName }} 会自动转换，流式输出和工具调用照常可用。
          </p>
          <dl class="border-foreground/80 mt-10 divide-y border-t-2 sm:mt-14">
            <div v-for="p in PROTOCOLS" :key="p.path" class="grid gap-x-8 gap-y-1 py-6 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.3fr)] sm:items-baseline">
              <dt class="text-xl font-semibold sm:text-2xl">
                {{ p.name }}
              </dt>
              <dd class="font-mono text-sm">
                {{ p.path }}
              </dd>
              <dd class="text-muted-foreground">
                {{ p.clients }}
              </dd>
            </div>
          </dl>
          <div class="mt-8 flex flex-wrap items-center gap-x-4 gap-y-2">
            <span class="text-muted-foreground text-sm">接口地址</span>
            <code class="min-w-0 font-mono text-base font-medium break-all" data-testid="landing-base-url">{{ origin }}/v1</code>
            <CopyButton :value="`${origin}/v1`" label="复制接口地址" />
          </div>
        </div>
      </section>
    </main>

    <LandingFooter />
  </div>
</template>

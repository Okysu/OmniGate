<script setup lang="ts">
import type { PlazaCurrency, PlazaModel } from '@/lib/types'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ArrowRight, Lock, LogIn } from '@lucide/vue'
import PlazaCatalog from '@/components/plaza/PlazaCatalog.vue'
import { Button } from '@/components/ui/button'
import { useSite } from '@/composables/useSite'
import { isApiError } from '@/lib/api'
import { plazaApi } from '@/lib/endpoints'
import { consolePath, loginLocation } from '@/lib/paths'
import { plazaCurrency } from '@/lib/plaza'
import { publicModelPlazaOf } from '@/lib/site'
import { isAbortError } from '@/lib/query'
import { useAuthStore } from '@/stores/auth'
import { useSystemStore } from '@/stores/system'
import LandingFooter from './LandingFooter.vue'
import LandingHeader from './LandingHeader.vue'

// Public model plaza (`/models`). With `site.publicModelPlaza = false` (system info) a
// signed-out visitor sees "登录后查看" without calling the API; a 401 from the API (e.g. the
// setting changed meanwhile, or an older backend without the flag) shows the same state.
const auth = useAuthStore()
const system = useSystemStore()
const { siteName } = useSite()

const items = ref<PlazaModel[]>([])
const resCurrency = ref<PlazaCurrency | null>(null)
const loading = ref(true)
const error = ref<unknown>(null)
const needsLogin = ref(false)
let controller: AbortController | null = null

async function load() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  loading.value = true
  error.value = null
  needsLogin.value = false
  try {
    await system.ensureLoaded()
    if (ctrl.signal.aborted)
      return
    if (!auth.user && !publicModelPlazaOf(system.info)) {
      needsLogin.value = true
      return
    }
    const res = await plazaApi.models({ signal: ctrl.signal, publicPage: true })
    items.value = res.items
    resCurrency.value = res.currency
  }
  catch (err) {
    if (isAbortError(err))
      return
    if (isApiError(err) && err.status === 401)
      needsLogin.value = true
    else
      error.value = err
  }
  finally {
    if (controller === ctrl)
      loading.value = false
  }
}
onMounted(() => {
  void load()
})
onBeforeUnmount(() => controller?.abort())

const currency = computed(() => plazaCurrency(resCurrency.value, system.info?.currency ?? null))
const loginTo = loginLocation('/models')
</script>

<template>
  <div class="bg-background text-foreground flex min-h-svh flex-col">
    <LandingHeader />

    <main class="flex-1">
      <section class="border-border bg-card border-b" data-enter>
        <div class="mx-auto flex w-full max-w-[1280px] flex-col gap-5 px-5 py-12 sm:px-10 sm:py-16 md:flex-row md:items-end md:justify-between">
          <div class="max-w-2xl space-y-3">
            <div class="enter-line flex flex-wrap items-center gap-2.5 text-[13px] font-medium" style="--enter-delay: 0ms">
              <span class="text-action">模型广场</span>
              <span v-if="!loading && !needsLogin && items.length" class="border-border bg-muted/70 text-muted-foreground rounded-full border px-2.5 py-0.5 font-mono text-[11px] tabular-nums">
                {{ items.length }} 个可用模型 · OpenAI / Anthropic / Responses
              </span>
            </div>
            <h1 class="enter-line text-3xl leading-[1.12] font-semibold tracking-tight text-balance sm:text-4xl" style="--enter-delay: 70ms">
              平台提供的模型与价格
            </h1>
            <p class="enter-item text-muted-foreground text-base leading-relaxed text-pretty" style="--enter-delay: 150ms">
              一个 API Key 调用全部模型，OpenAI 与 Anthropic 协议均可使用。token 价格按每 100 万 tokens 计（部分模型按次、按张或按时长计费），以实际计费为准。
            </p>
          </div>
          <Button v-if="auth.user" variant="outline" size="lg" as-child class="enter-item h-10 self-start md:self-auto" style="--enter-delay: 200ms" data-testid="plaza-my-models">
            <RouterLink :to="consolePath('my-models')">
              我的模型
              <ArrowRight class="m-arrow" />
            </RouterLink>
          </Button>
        </div>
      </section>

      <section class="mx-auto w-full max-w-[1280px] px-5 py-10 sm:px-10 sm:py-12">
        <div v-if="needsLogin" class="surface-card-highlight bg-card border-border flex flex-col items-center gap-4 rounded-2xl border px-6 py-20 text-center" data-testid="plaza-login-required">
          <span class="bg-muted border-border text-foreground flex size-12 items-center justify-center rounded-xl border">
            <Lock class="size-5" />
          </span>
          <div class="space-y-1.5">
            <p class="text-lg font-semibold">
              登录后查看
            </p>
            <p class="text-muted-foreground max-w-md text-sm leading-relaxed">
              {{ siteName }} 的模型广场仅对已登录用户开放。登录后即可查看全部模型、价格与调用示例。
            </p>
          </div>
          <Button size="lg" class="mt-1 h-10 px-5" as-child data-testid="plaza-login-cta">
            <RouterLink :to="loginTo">
              <LogIn />
              登录查看模型
            </RouterLink>
          </Button>
        </div>
        <PlazaCatalog
          v-else
          :items="items"
          :loading="loading"
          :error="error"
          :currency="currency"
          empty-title="暂无公开模型"
          empty-description="平台还没有对所有用户开放的模型。"
          @retry="load"
        />
      </section>
    </main>

    <LandingFooter />
  </div>
</template>

<script setup lang="ts">
import type { AuthProvider } from '@/lib/types'
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, ArrowRight, Ban, CircleAlert, Gift, KeyRound, Loader2, LogIn, Settings2, ShieldCheck, Wallet, Zap } from '@lucide/vue'
import AccountAppeal from './AccountAppeal.vue'
import AppLogo from '@/components/AppLogo.vue'
import GithubIcon from '@/components/GithubIcon.vue'
import ThemeToggle from '@/components/layout/ThemeToggle.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { errorMessage } from '@/lib/api'
import { authApi } from '@/lib/endpoints'
import { safeRedirect } from '@/lib/paths'
import { loadInviteCode, normalizeInviteCode } from '@/lib/referral'
import { landingEnabledOf, siteNameOf } from '@/lib/site'
import { disabledNotice } from '@/lib/userAdmin'
import { useSystemStore } from '@/stores/system'

const route = useRoute()
const system = useSystemStore()
const siteName = computed(() => siteNameOf(system.info))
const landingEnabled = computed(() => landingEnabledOf(system.info))

const providers = ref<AuthProvider[]>([])
const loading = ref(true)
const loadError = ref<string | null>(null)
const pendingProvider = ref<string | null>(null)

const LOGIN_ERRORS: Record<string, string> = {
  registration_closed: '系统当前未开放注册，请联系管理员为你创建账号。',
  not_allowed: '你的账号不在允许登录的名单中，请联系管理员。',
  account_disabled: '账号已被停用，请联系管理员。',
  state_mismatch: '登录流程失败，请重试。',
  oauth_failed: '登录流程失败，请重试。',
  unknown_provider: '该登录方式不存在或已被管理员停用。',
  rate_limited: '登录尝试过于频繁，请稍后再试。',
}

/** `?error=account_disabled` (phase7 §2.1), optionally with `reason` / `until`. */
const appealEnded = ref(false)
const disabled = computed(() => disabledNotice(route.query))

const loginError = computed<string | null>(() => {
  const raw = route.query.error
  const code = Array.isArray(raw) ? raw[0] : raw
  if (!code || disabled.value)
    return null
  return LOGIN_ERRORS[code] ?? `登录失败，请稍后重试（错误代码：${code}）。`
})

const redirect = computed(() => safeRedirect(route.query.redirect))

/** phase15 §4.2: invite code from this URL or remembered from an earlier page (30 days). */
const invite = computed(() => normalizeInviteCode(route.query.invite) ?? loadInviteCode())

const registrationHint = computed(() => {
  switch (system.info?.registrationMode) {
    case 'open': return '首次登录将自动创建账号。'
    case 'restricted': return '仅允许名单内的账号注册。'
    case 'closed': return '当前未开放注册，仅已有账号可登录。'
    default: return null
  }
})

const HIGHLIGHTS = [
  { icon: Zap, title: '多协议统一入口', detail: 'OpenAI Chat、Responses 与 Anthropic Messages 无缝互转。' },
  { icon: ShieldCheck, title: '多上游自动故障切换', detail: '上游限流或异常自动熔断并切至健康通道。' },
  { icon: Wallet, title: '逐条透明计费', detail: '每次请求的耗时、Token 与花费均可实时追溯。' },
]

async function loadProviders() {
  loading.value = true
  loadError.value = null
  try {
    const res = await authApi.providers()
    providers.value = res.providers
  }
  catch (err) {
    loadError.value = errorMessage(err)
  }
  finally {
    loading.value = false
  }
}

function login(p: AuthProvider) {
  pendingProvider.value = p.id
  // Full-page navigation: the backend redirects to the IdP and back.
  window.location.assign(authApi.loginUrl(p.id, redirect.value, invite.value))
}

onMounted(() => {
  void loadProviders()
  void system.ensureLoaded()
})
</script>

<template>
  <div class="bg-background text-foreground grid min-h-svh lg:grid-cols-12" data-enter>
    <!-- Left editorial brand panel (bold deep obsidian architectural stage on desktop) -->
    <aside class="login-stage relative hidden flex-col justify-between overflow-hidden border-r border-white/10 bg-[#0c0d10] p-10 text-zinc-100 lg:col-span-6 lg:flex xl:p-14">
      <div class="login-blueprint pointer-events-none absolute inset-0 opacity-35" aria-hidden="true" />

      <div class="relative z-10 flex items-center justify-between gap-4">
        <RouterLink v-if="landingEnabled" to="/" class="focus-visible:ring-ring inline-flex items-center gap-2 rounded-md outline-none focus-visible:ring-2" :aria-label="`${siteName} 首页`">
          <AppLogo class="text-base text-white" />
        </RouterLink>
        <AppLogo v-else class="text-base text-white" />

        <RouterLink
          v-if="landingEnabled"
          to="/"
          class="m-link inline-flex items-center gap-1.5 text-[13px] font-medium text-zinc-400 transition-colors hover:text-white"
        >
          <ArrowLeft class="size-3.5" />
          返回首页
        </RouterLink>
      </div>

      <div class="relative z-10 my-auto max-w-lg space-y-8 py-12">
        <div class="space-y-3.5">
          <div class="enter-line inline-flex items-center gap-2 font-mono text-xs text-blue-400" style="--enter-delay: 0ms">
            <span class="relative flex size-2">
              <span class="m-live-ring absolute inline-flex h-full w-full rounded-full bg-blue-400" />
              <span class="relative inline-flex size-2 rounded-full bg-blue-400" />
            </span>
            <span>UNIFIED AI GATEWAY</span>
          </div>
          <h1 class="enter-line text-4xl leading-[1.1] font-semibold tracking-tight text-balance text-white xl:text-[44px]" style="--enter-delay: 80ms">
            一个入口，<br>
            接入所有大模型。
          </h1>
          <p class="enter-item text-base leading-relaxed text-zinc-400" style="--enter-delay: 160ms">
            登录后即可创建 API Key、查看模型广场实时定价、管理自有上游通道与订阅配额。
          </p>
        </div>

        <ul class="enter-item divide-y divide-white/10 border-y border-white/10" style="--enter-delay: 240ms">
          <li v-for="h in HIGHLIGHTS" :key="h.title" class="flex items-start gap-3.5 py-4">
            <span class="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border border-white/12 bg-white/6 text-zinc-100">
              <component :is="h.icon" class="size-4" aria-hidden="true" />
            </span>
            <div class="min-w-0 space-y-0.5">
              <p class="text-sm font-medium text-white">
                {{ h.title }}
              </p>
              <p class="text-[13px] leading-relaxed text-zinc-400">
                {{ h.detail }}
              </p>
            </div>
          </li>
        </ul>

        <!-- Mini live protocol status strip -->
        <div class="enter-item flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-400" style="--enter-delay: 320ms">
          <span class="rounded border border-white/12 bg-white/5 px-2.5 py-1 text-zinc-200">/v1/chat/completions</span>
          <span class="rounded border border-white/12 bg-white/5 px-2.5 py-1 text-zinc-200">/v1/messages</span>
          <span class="rounded border border-white/12 bg-white/5 px-2.5 py-1 text-zinc-200">/v1/responses</span>
        </div>
      </div>

      <div class="relative z-10 flex items-center justify-between text-xs text-zinc-500">
        <span>{{ siteName }}</span>
        <span v-if="system.info?.version" class="font-mono">{{ system.info.version }}</span>
      </div>
    </aside>

    <!-- Right authentication column -->
    <main class="relative flex flex-col items-center justify-center p-5 sm:p-10 lg:col-span-6">
      <div class="absolute top-4 right-4 left-4 flex items-center justify-between sm:top-6 sm:right-6 sm:left-6 lg:left-auto">
        <RouterLink v-if="landingEnabled" to="/" class="lg:hidden" :aria-label="`${siteName} 首页`">
          <AppLogo class="text-base" />
        </RouterLink>
        <div v-else class="lg:hidden">
          <AppLogo class="text-base" />
        </div>
        <ThemeToggle />
      </div>

      <div class="enter-item flex w-full max-w-[400px] flex-col gap-6 pt-12 lg:pt-0" style="--enter-delay: 100ms">
        <Card class="p-0">
          <CardHeader class="space-y-1.5 px-6 pt-7 pb-2">
            <CardTitle class="text-2xl font-semibold tracking-tight">
              登录 {{ siteName }}
            </CardTitle>
            <CardDescription class="text-sm">
              使用已配置的身份提供方登录控制台
            </CardDescription>
          </CardHeader>

          <CardContent class="space-y-4 px-6 py-5">
            <div
              v-if="disabled"
              role="alert"
              class="border-destructive/30 bg-destructive/5 flex gap-2.5 rounded-lg border p-3.5 text-sm"
              data-testid="account-disabled"
            >
              <Ban class="text-destructive mt-0.5 size-4 shrink-0" />
              <div class="min-w-0 space-y-1">
                <p class="text-destructive font-medium">
                  {{ appealEnded ? '本次封禁已结束' : '账号已被封禁' }}
                </p>
                <p v-if="!appealEnded && disabled.reason" class="break-all">
                  原因：{{ disabled.reason }}
                </p>
                <p v-if="!appealEnded" class="text-muted-foreground text-xs">
                  {{ disabled.until ? `将于 ${disabled.until} 自动恢复` : '如有异议，可提交申诉。' }}
                </p>
                <AccountAppeal @status="value => appealEnded = value === 'approved' || value === 'closed'" />
              </div>
            </div>
            <div
              v-else-if="loginError"
              role="alert"
              class="border-destructive/30 bg-destructive/5 text-destructive flex gap-2.5 rounded-lg border p-3.5 text-sm"
            >
              <CircleAlert class="mt-0.5 size-4 shrink-0" />
              <span>{{ loginError }}</span>
            </div>

            <div v-if="loading" class="space-y-2.5">
              <Skeleton class="h-11 w-full rounded-md" />
              <Skeleton class="h-11 w-full rounded-md" />
            </div>

            <div v-else-if="loadError" class="space-y-3 rounded-lg border border-dashed p-5 text-center">
              <p class="text-muted-foreground text-sm">
                无法获取登录方式：{{ loadError }}
              </p>
              <Button variant="outline" size="sm" @click="loadProviders">
                重试
              </Button>
            </div>

            <div v-else-if="providers.length === 0" class="space-y-3 rounded-lg border border-dashed p-4 text-sm">
              <div class="flex items-center gap-2 font-medium">
                <Settings2 class="size-4" />
                管理员尚未配置登录方式
              </div>
              <p class="text-muted-foreground leading-relaxed">
                OmniGate 仅支持通过外部身份提供方登录。请在服务端设置以下环境变量后重启服务：
              </p>
              <ul class="text-muted-foreground bg-muted/60 space-y-1 rounded-md p-2.5 font-mono text-xs break-all">
                <li>OMNIGATE_AUTH_GITHUB_CLIENT_ID</li>
                <li>OMNIGATE_AUTH_GITHUB_CLIENT_SECRET</li>
              </ul>
              <p class="text-muted-foreground text-xs leading-relaxed">
                或配置 OIDC 提供方（<code class="font-mono">OMNIGATE_AUTH_OIDC_&lt;ID&gt;_ISSUER</code>、<code class="font-mono">OMNIGATE_AUTH_OIDC_&lt;ID&gt;_CLIENT_ID</code> 等），详见部署文档。
              </p>
            </div>

            <div v-else class="flex flex-col gap-2.5">
              <Button
                v-for="(p, idx) in providers"
                :key="p.id"
                :variant="idx === 0 ? 'default' : 'outline'"
                size="lg"
                class="h-11 w-full justify-between px-4 text-[15px]"
                :disabled="pendingProvider !== null"
                @click="login(p)"
              >
                <span class="inline-flex items-center gap-2.5">
                  <Loader2 v-if="pendingProvider === p.id" class="size-4 animate-spin" />
                  <GithubIcon v-else-if="p.type === 'github'" class="size-4" />
                  <KeyRound v-else-if="p.type === 'oidc'" class="size-4" />
                  <LogIn v-else class="size-4" />
                  <span>使用 {{ p.displayName }} 登录</span>
                </span>
                <ArrowRight class="m-arrow size-4 opacity-70" />
              </Button>
            </div>
          </CardContent>

          <CardFooter v-if="registrationHint || invite" class="border-border/70 bg-muted/30 flex-col justify-center gap-1.5 border-t px-6 py-4">
            <p v-if="registrationHint" class="text-muted-foreground text-center text-xs">
              {{ registrationHint }}
            </p>
            <p v-if="invite" class="text-action inline-flex items-center gap-1.5 text-center text-xs font-medium" data-testid="invite-hint">
              <Gift class="size-3.5" aria-hidden="true" />
              通过邀请链接注册
            </p>
          </CardFooter>
        </Card>

        <p v-if="system.info" class="text-muted-foreground text-center font-mono text-xs lg:hidden">
          {{ system.info.name }} · {{ system.info.version }}
        </p>
      </div>
    </main>
  </div>
</template>

<style scoped>
.login-blueprint {
  background-image:
    linear-gradient(to right, rgba(255, 255, 255, 0.06) 1px, transparent 1px),
    linear-gradient(to bottom, rgba(255, 255, 255, 0.06) 1px, transparent 1px);
  background-size: 48px 48px;
  mask-image: radial-gradient(ellipse 85% 75% at 25% 20%, black 25%, transparent 80%);
}
</style>
